// Package access issues the credentials that people and pipelines use in a tenant.
package access

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"sigs.k8s.io/yaml"

	"github.com/ahmz1833/k8s-essentials/internal/run"
)

const (
	// CertificateLifetime is what is asked for; a cluster may grant less.
	CertificateLifetime = 365 * 24 * time.Hour
	pipelineNamespace   = "ci-identities"
	pipelineLabel       = "k8s-essentials.io/pipeline-of"
)

type Issuer struct {
	Runner  run.Runner
	Context string
	// Server replaces the address in the admin's kubeconfig, which may only work for the admin.
	Server string
}

// Credential is a login that has been issued but not yet put in a kubeconfig.
type Credential struct {
	Name    string
	User    map[string]any
	Expires time.Time
}

// NewIdentity adds a random suffix, so that a revoked name is never used again.
func NewIdentity(name string) (string, error) {
	suffix := make([]byte, 3)
	if _, err := rand.Read(suffix); err != nil {
		return "", err
	}
	return name + "-" + hex.EncodeToString(suffix), nil
}

// BaseName is the part of an identity that stays the same when it is rotated.
func BaseName(identity string) string {
	return identity[:max(0, strings.LastIndex(identity, "-"))]
}

// Certificate has the cluster sign a new client certificate. The private key never leaves this process.
func (i Issuer) Certificate(ctx context.Context, identity string) (Credential, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Credential{}, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return Credential{}, err
	}
	request, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: identity, Organization: []string{"tenants"}},
	}, key)
	if err != nil {
		return Credential{}, err
	}
	signed, err := i.sign(ctx, pemBlock("CERTIFICATE REQUEST", request))
	if err != nil {
		return Credential{}, err
	}
	block, _ := pem.Decode(signed)
	if block == nil {
		return Credential{}, errors.New("the cluster returned no certificate")
	}
	certificate, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return Credential{}, err
	}
	return Credential{
		Name:    identity,
		Expires: certificate.NotAfter,
		User: map[string]any{
			"client-certificate-data": base64.StdEncoding.EncodeToString(signed),
			"client-key-data":         base64.StdEncoding.EncodeToString(pemBlock("PRIVATE KEY", keyDER)),
		},
	}, nil
}

func (i Issuer) sign(ctx context.Context, request []byte) ([]byte, error) {
	name, err := NewIdentity("k8s-essentials")
	if err != nil {
		return nil, err
	}
	manifest, err := json.Marshal(map[string]any{
		"apiVersion": "certificates.k8s.io/v1",
		"kind":       "CertificateSigningRequest",
		"metadata":   map[string]any{"name": name},
		"spec": map[string]any{
			"request":           request,
			"signerName":        "kubernetes.io/kube-apiserver-client",
			"expirationSeconds": int(CertificateLifetime.Seconds()),
			"usages":            []string{"client auth"},
		},
	})
	if err != nil {
		return nil, err
	}
	create := i.kubectl("create", "-f", "-")
	create.Stdin = manifest
	if _, err := i.Runner.Read(ctx, create); err != nil {
		return nil, err
	}
	// The request is only a means to an end, so it is removed even after an interrupt.
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_, _ = i.Runner.Read(cleanup, i.kubectl("delete", "certificatesigningrequest", name, "--ignore-not-found"))
	}()
	if _, err := i.Runner.Read(ctx, i.kubectl("certificate", "approve", name)); err != nil {
		return nil, err
	}
	resource := "certificatesigningrequest/" + name
	if _, err := i.Runner.Read(ctx, i.kubectl("wait", "--for=jsonpath={.status.certificate}", resource, "--timeout=30s")); err != nil {
		return nil, fmt.Errorf("the cluster did not sign the certificate; some managed clusters don't support client certificates: %w", err)
	}
	encoded, err := i.Runner.Read(ctx, i.kubectl("get", resource, "-o", "jsonpath={.status.certificate}"))
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(string(encoded))
}

// accountName is the ServiceAccount of a pipeline. All tenants' pipelines share one namespace.
func accountName(tenant, pipeline string) string {
	return tenant + "-" + pipeline
}

// Token reads the token of a pipeline that is already installed.
func (i Issuer) Token(ctx context.Context, tenant, pipeline string) (Credential, error) {
	name := accountName(tenant, pipeline)
	resource := "secret/" + name
	if _, err := i.Runner.Read(ctx, i.kubectl("wait", "-n", pipelineNamespace, "--for=jsonpath={.data.token}", resource, "--timeout=30s")); err != nil {
		return Credential{}, fmt.Errorf("%s has no token yet; is the tenant applied? %w", name, err)
	}
	encoded, err := i.Runner.Read(ctx, i.kubectl("get", "-n", pipelineNamespace, resource, "-o", "jsonpath={.data.token}"))
	if err != nil {
		return Credential{}, err
	}
	token, err := base64.StdEncoding.DecodeString(string(encoded))
	return Credential{Name: name, User: map[string]any{"token": string(token)}}, err
}

// PipelinesCreated returns when each installed pipeline got its token, by full name.
func (i Issuer) PipelinesCreated(ctx context.Context) (map[string]time.Time, error) {
	output, err := i.Runner.Read(ctx, i.kubectl("get", "serviceaccounts", "-n", pipelineNamespace, "-l", pipelineLabel, "-o", "json"))
	if err != nil {
		return nil, err
	}
	var accounts struct {
		Items []struct {
			Metadata struct {
				Name              string    `json:"name"`
				CreationTimestamp time.Time `json:"creationTimestamp"`
			} `json:"metadata"`
		} `json:"items"`
	}
	if err := json.Unmarshal(output, &accounts); err != nil {
		return nil, err
	}
	created := map[string]time.Time{}
	for _, account := range accounts.Items {
		created[account.Metadata.Name] = account.Metadata.CreationTimestamp
	}
	return created, nil
}

// Endpoint returns the cluster entry for the kubeconfigs handed out.
func (i Issuer) Endpoint(ctx context.Context) (map[string]any, error) {
	output, err := i.Runner.Read(ctx, i.kubectl("config", "view", "--raw", "--minify", "--flatten", "-o", "json"))
	if err != nil {
		return nil, err
	}
	var config struct {
		Clusters []struct {
			Cluster map[string]any `json:"cluster"`
		} `json:"clusters"`
	}
	if err := json.Unmarshal(output, &config); err != nil {
		return nil, err
	}
	if len(config.Clusters) == 0 {
		return nil, fmt.Errorf("the context %s names no cluster", i.Context)
	}
	endpoint := config.Clusters[0].Cluster
	if i.Server != "" {
		endpoint["server"] = i.Server
	}
	return endpoint, nil
}

// OnlyLocal reports whether the address works only on the admin's own machine.
func OnlyLocal(endpoint map[string]any) bool {
	server, _ := endpoint["server"].(string)
	address, err := url.Parse(server)
	if err != nil {
		return false
	}
	host := address.Hostname()
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

// Kubeconfig puts a credential in a file that works by itself.
func Kubeconfig(clusterName, namespace string, endpoint map[string]any, credential Credential) ([]byte, error) {
	return yaml.Marshal(map[string]any{
		"apiVersion":      "v1",
		"kind":            "Config",
		"current-context": clusterName,
		"clusters":        []any{map[string]any{"name": clusterName, "cluster": endpoint}},
		"users":           []any{map[string]any{"name": credential.Name, "user": credential.User}},
		"contexts": []any{map[string]any{
			"name":    clusterName,
			"context": map[string]any{"cluster": clusterName, "user": credential.Name, "namespace": namespace},
		}},
	})
}

func (i Issuer) kubectl(args ...string) run.Command {
	return run.Command{Name: "kubectl", Args: append([]string{"--context", i.Context}, args...)}
}

func pemBlock(kind string, data []byte) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: data})
}

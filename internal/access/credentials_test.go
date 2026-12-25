package access

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"sigs.k8s.io/yaml"

	"github.com/ahmz1833/k8s-essentials/internal/run"
)

// signer stands in for a cluster that signs certificate requests.
type signer struct {
	t           *testing.T
	refuse      bool
	certificate string
	verbs       []string
}

func (s *signer) Stream(context.Context, run.Command) error { return nil }

func (s *signer) Read(_ context.Context, command run.Command) ([]byte, error) {
	verb := command.Args[2]
	s.verbs = append(s.verbs, verb)
	switch verb {
	case "create":
		s.sign(command.Stdin)
	case "wait":
		if s.refuse {
			return nil, errors.New("timed out")
		}
	case "get":
		return []byte(s.certificate), nil
	}
	return nil, nil
}

func (s *signer) sign(manifest []byte) {
	if strings.Contains(string(manifest), "PRIVATE KEY") {
		s.t.Error("the private key was sent to the cluster")
	}
	var object struct {
		Spec struct {
			Request []byte `json:"request"`
		} `json:"spec"`
	}
	if err := json.Unmarshal(manifest, &object); err != nil {
		s.t.Fatal(err)
	}
	block, _ := pem.Decode(object.Spec.Request)
	request, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		s.t.Fatal(err)
	}
	authority, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		s.t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: request.Subject, NotAfter: time.Date(2030, 6, 1, 0, 0, 0, 0, time.UTC)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, request.PublicKey, authority)
	if err != nil {
		s.t.Fatal(err)
	}
	s.certificate = base64.StdEncoding.EncodeToString(pemBlock("CERTIFICATE", der))
}

func TestCertificateBelongsToItsKeyAndIdentity(t *testing.T) {
	cluster := &signer{t: t}
	credential, err := Issuer{Runner: cluster, Context: "test"}.Certificate(t.Context(), "ann@example.com-aaaaaa")
	if err != nil {
		t.Fatal(err)
	}
	decode := func(key string) []byte {
		data, err := base64.StdEncoding.DecodeString(credential.User[key].(string))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	pair, err := tls.X509KeyPair(decode("client-certificate-data"), decode("client-key-data"))
	if err != nil {
		t.Fatal(err)
	}
	if got := pair.Leaf.Subject.CommonName; got != "ann@example.com-aaaaaa" {
		t.Errorf("got name %s", got)
	}
	if credential.Expires.Year() != 2030 {
		t.Errorf("got expiry %s, want the one the cluster granted", credential.Expires)
	}
}

func TestSigningRequestIsRemovedWhenItFails(t *testing.T) {
	cluster := &signer{t: t, refuse: true}
	_, err := Issuer{Runner: cluster, Context: "test"}.Certificate(t.Context(), "ann@example.com-aaaaaa")
	if err == nil || !strings.Contains(err.Error(), "did not sign") {
		t.Fatalf("got error %v", err)
	}
	if !slices.Contains(cluster.verbs, "delete") {
		t.Fatalf("ran only %v", cluster.verbs)
	}
}

func TestIdentities(t *testing.T) {
	first, err := NewIdentity("ann-marie@example.com")
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewIdentity(BaseName(first))
	if err != nil {
		t.Fatal(err)
	}
	pattern := regexp.MustCompile(`^ann-marie@example\.com-[0-9a-f]{6}$`)
	if !pattern.MatchString(first) || !pattern.MatchString(second) || first == second {
		t.Fatalf("got %s, then %s", first, second)
	}
}

func TestKubeconfigStandsAlone(t *testing.T) {
	endpoint := map[string]any{"server": "https://k8s.example.com", "certificate-authority-data": "Q0E="}
	content, err := Kubeconfig("prod", "pay", endpoint, Credential{Name: "pay-gitlab-cccccc", User: map[string]any{"token": "secret"}})
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		CurrentContext string `json:"current-context"`
		Contexts       []struct {
			Name    string            `json:"name"`
			Context map[string]string `json:"context"`
		} `json:"contexts"`
	}
	if err := yaml.Unmarshal(content, &config); err != nil {
		t.Fatal(err)
	}
	current := config.Contexts[0]
	if current.Name != config.CurrentContext || current.Context["namespace"] != "pay" || current.Context["user"] != "pay-gitlab-cccccc" {
		t.Fatalf("got\n%s", content)
	}
}

func TestOnlyLocal(t *testing.T) {
	for server, want := range map[string]bool{
		"https://127.0.0.1:6443": true, "https://localhost:6443": true, "https://[::1]:6443": true, "https://0.0.0.0:6443": true,
		"https://10.0.0.1:6443": false, "https://k8s.example.com": false,
	} {
		if got := OnlyLocal(map[string]any{"server": server}); got != want {
			t.Errorf("%s: got %t", server, got)
		}
	}
}

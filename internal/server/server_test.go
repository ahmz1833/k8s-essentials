package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ahmz1833/k8s-essentials/internal/catalog"
	"github.com/ahmz1833/k8s-essentials/internal/cluster"
	"github.com/ahmz1833/k8s-essentials/internal/deploy"
	"github.com/ahmz1833/k8s-essentials/internal/run"
)

const (
	root       = "../.."
	tenantYAML = "# Keep me\nnamespaces: [{name: red}]\n"
)

type fake struct{ out io.Writer }

func (fake) Read(_ context.Context, command run.Command) ([]byte, error) {
	text := command.String()
	switch {
	case strings.Contains(text, "version -o json"):
		return []byte(`{"serverVersion":{"gitVersion":"v1.33.2"}}`), nil
	case strings.Contains(text, "plugin list"):
		return []byte("diff\t3.15.16\n"), nil
	case strings.Contains(text, "helm list"):
		return []byte(`[{"name":"platform","namespace":"k8s-essentials","status":"deployed"},{"name":"tenant-red","namespace":"k8s-essentials","status":"deployed"}]`), nil
	case strings.Contains(text, "get namespaces"):
		return []byte(`{"items":[]}`), nil
	case strings.Contains(text, "get values"):
		return []byte(`{}`), nil
	case strings.Contains(text, "diff upgrade"):
		return []byte("+ changed\n"), nil
	case strings.Contains(text, "config view"):
		return []byte(`{"clusters":[{"cluster":{"server":"https://api.example.com"}}]}`), nil
	case strings.Contains(text, "{.data.token}") && strings.Contains(text, " get "):
		return []byte("dG9rZW4="), nil
	}
	return nil, nil
}

func (f fake) Stream(_ context.Context, command run.Command) error {
	_, err := io.WriteString(f.out, "$ "+command.Name+"\n")
	return err
}

type client struct {
	t *testing.T
	http.Client
	base string
	dir  string
	stop func()
}

func start(t *testing.T) *client {
	t.Helper()
	clusters, cache := t.TempDir(), t.TempDir()
	dir := filepath.Join(clusters, "test")
	files := map[string]string{
		"cluster.yaml": "{context: a, podCIDRs: [10.0.0.0/16]}", "tenants/red.yaml": tenantYAML,
		"platform.yaml": "{metrics: {enabled: false}, logging: {enabled: false}}", "operators.yaml": "traefik: {enabled: true}",
	}
	for name, content := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	server := &Server{
		Root: root, Clusters: clusters, Pages: fstest.MapFS{"index.html": {Data: []byte("page")}}, Runner: fake{io.Discard},
		Deployer: func(name string, out io.Writer) (deploy.Deployer, error) {
			operators, err := catalog.Load(root, "")
			if err != nil {
				return deploy.Deployer{}, err
			}
			target, err := cluster.Load(root, filepath.Join(clusters, name), operators)
			return deploy.Deployer{Cluster: target, Runner: fake{out}, Out: out, CacheDir: cache}, err
		},
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	links, ended := make(chan string, 1), make(chan struct{})
	go func() {
		defer close(ended)
		_ = server.Run(ctx, listener, func(link string) { links <- link })
	}()
	stop := func() { cancel(); <-ended }
	t.Cleanup(stop)
	base, token, _ := strings.Cut(<-links, "/#token=")
	return &client{t: t, Client: http.Client{Transport: bearer(token)}, base: base, dir: dir, stop: stop}
}

type bearer string

func (b bearer) RoundTrip(request *http.Request) (*http.Response, error) {
	request.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(request)
}

func (c *client) call(method, path, body string) (status int, answer map[string]any) {
	c.t.Helper()
	request, err := http.NewRequest(method, c.base+path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	response, err := c.Do(request)
	if err != nil {
		c.t.Fatal(err)
	}
	defer response.Body.Close()
	_ = json.NewDecoder(response.Body).Decode(&answer)
	return response.StatusCode, answer
}

func (c *client) read(name string) string {
	content, err := os.ReadFile(filepath.Join(c.dir, name))
	if err != nil {
		c.t.Fatal(err)
	}
	return string(content)
}

func (c *client) waitFor(state string) map[string]any {
	c.t.Helper()
	for range 500 {
		_, view := c.call("GET", "/api/clusters/test", "")
		job, _ := view["job"].(map[string]any)
		if job["state"] == state {
			return job
		}
		if job["state"] == stateFailed {
			c.t.Fatalf("job failed: %v", job)
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.t.Fatalf("the job never got to %s", state)
	return nil
}

func TestStrangersAreKeptOut(t *testing.T) {
	c := start(t)
	tests := map[string]struct {
		withToken    bool
		host, origin string
		want         int
	}{
		"no token":        {false, "", "", http.StatusUnauthorized},
		"signed in":       {true, "", "", http.StatusOK},
		"rebound name":    {true, "evil.example.com", "", http.StatusForbidden},
		"another website": {true, "", "https://evil.example.com", http.StatusForbidden},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			request, _ := http.NewRequest("POST", c.base+"/api/clusters/test/apply", strings.NewReader("{"))
			if test.want == http.StatusOK {
				request, _ = http.NewRequest("GET", c.base+"/api/clusters", nil)
			}
			if test.host != "" {
				request.Host = test.host
			}
			if test.origin != "" {
				request.Header.Set("Origin", test.origin)
			}
			caller := &http.Client{}
			if test.withToken {
				caller = &c.Client
			}
			response, err := caller.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			if response.StatusCode != test.want {
				t.Errorf("got %d, want %d", response.StatusCode, test.want)
			}
		})
	}
}

func TestSavingNeverOverwritesAnotherEdit(t *testing.T) {
	c := start(t)
	version := versionOf([]byte(tenantYAML))
	path := "/api/clusters/test/files/tenants/red.yaml"
	save := func(content, version string) (int, map[string]any) {
		body, _ := json.Marshal(map[string]string{"content": content, "version": version})
		return c.call("PUT", path, string(body))
	}
	if status, _ := save("a: [", version); status != http.StatusBadRequest {
		t.Errorf("invalid YAML: got %d", status)
	}
	status, answer := save("namespaces: []\n", version)
	if status != http.StatusOK || answer["problem"] == "" {
		t.Errorf("an unfinished file must be saved with its problem shown: %d %v", status, answer)
	}
	if status, _ := save(tenantYAML, version); status != http.StatusConflict {
		t.Errorf("stale version: got %d", status)
	}
}

func TestOnlySettingsFilesAreWritten(t *testing.T) {
	c := start(t)
	for _, name := range []string{"secrets.sops.yaml", "..%2f..%2fescape.yaml", "tenants/..%2f..%2fcluster.yaml", ".sops.yaml"} {
		if status, _ := c.call("PUT", "/api/clusters/test/files/"+name, `{"content":"a: b"}`); status < 400 {
			t.Errorf("%s was written", name)
		}
	}
	for _, name := range []string{"..", "a%2fb", ""} {
		if status, _ := c.call("POST", "/api/clusters", `{"name":"`+name+`"}`); status < 400 {
			t.Errorf("cluster %q was created", name)
		}
	}
}

func TestNewClusterStartsFromAnExample(t *testing.T) {
	c := start(t)
	if status, answer := c.call("POST", "/api/clusters", `{"name":"mine","example":"multitenant-paas","context":"prod"}`); status != http.StatusOK {
		t.Fatalf("got %d %v", status, answer)
	}
	_, view := c.call("GET", "/api/clusters/mine", "")
	if view["problem"] != "" || len(view["files"].([]any)) != 6 {
		t.Errorf("got %v", view)
	}
	if content := c.read("../mine/cluster.yaml"); !strings.Contains(content, "context: prod\n") {
		t.Errorf("got %s", content)
	}
}

func TestCreatingTwiceKeepsTheFirst(t *testing.T) {
	c := start(t)
	results := make(chan int, 8)
	for range cap(results) {
		go func() {
			status, _ := c.call("POST", "/api/clusters", `{"name":"mine","example":"multitenant-paas","context":"prod"}`)
			results <- status
		}()
	}
	created := 0
	for range cap(results) {
		if <-results == http.StatusOK {
			created++
		}
	}
	if _, view := c.call("GET", "/api/clusters/mine", ""); created != 1 || view["problem"] != "" {
		t.Errorf("created %d times: %v", created, view["problem"])
	}
}

func TestSavingKeepsALinkedFileShared(t *testing.T) {
	c := start(t)
	shared := filepath.Join(t.TempDir(), "shared.yaml")
	if err := os.WriteFile(shared, []byte("a: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, filepath.Join(c.dir, "tenant-defaults.yaml")); err != nil {
		t.Fatal(err)
	}
	body := `{"content":"a: 2\n","version":"` + versionOf([]byte("a: 1\n")) + `"}`
	if status, answer := c.call("PUT", "/api/clusters/test/files/tenant-defaults.yaml", body); status != http.StatusOK {
		t.Fatalf("got %d %v", status, answer)
	}
	if content, _ := os.ReadFile(shared); string(content) != "a: 2\n" {
		t.Errorf("got %s", content)
	}
}

func TestDeclinedJobHoldsTheClusterUntilItsEditsAreUndone(t *testing.T) {
	jobs := jobs{latest: map[string]*job{}}
	undo := make(chan struct{})
	started, err := jobs.start(t.Context(), "test", func(ctx context.Context, job *job) error {
		job.confirm(ctx, &deploy.Plan{})
		<-undo
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for started.view().State != stateConfirm {
		time.Sleep(time.Millisecond)
	}
	if err := started.reply(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if jobs.whenIdle("test", func() error { return nil }) == nil {
		t.Error("a file was saved before the declined edit was undone")
	}
	close(undo)
	jobs.group.Wait()
	if state := started.view().State; state != stateCancelled {
		t.Errorf("got %s", state)
	}
}

func TestQuestionNamesTheContextThatWillChange(t *testing.T) {
	c := start(t)
	settings := strings.Replace(c.read("cluster.yaml"), "context: a", "context: other", 1)
	if err := os.WriteFile(filepath.Join(c.dir, "cluster.yaml"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	c.call("POST", "/api/clusters/test/apply", `{"only":["platform"]}`)
	if job := c.waitFor(stateConfirm); job["context"] != "other" {
		t.Errorf("got %v", job["context"])
	}
}

func TestPipelineIsAddedOnlyAfterConfirming(t *testing.T) {
	c := start(t)
	add := `{"action":"add-pipeline","tenant":"red","name":"gitlab"}`

	if status, answer := c.call("POST", "/api/clusters/test/access", add); status != http.StatusOK {
		t.Fatalf("got %d %v", status, answer)
	}
	job := c.waitFor(stateConfirm)
	if status, _ := c.call("POST", "/api/clusters/test/apply", "{}"); status != http.StatusConflict {
		t.Errorf("a second change started: %d", status)
	}
	c.call("POST", "/api/jobs/"+job["id"].(string)+"/answer", `{"accept":false}`)
	c.waitFor(stateCancelled)
	if content := c.read("tenants/red.yaml"); content != tenantYAML {
		t.Errorf("declining left a change behind: %s", content)
	}

	c.call("POST", "/api/clusters/test/access", add)
	job = c.waitFor(stateConfirm)
	id := job["id"].(string)
	c.call("POST", "/api/jobs/"+id+"/answer", `{"accept":true}`)
	job = c.waitFor(stateDone)
	if content := c.read("tenants/red.yaml"); !strings.Contains(content, "# Keep me") || !strings.Contains(content, "- gitlab-") {
		t.Errorf("got %s", content)
	}
	names := job["kubeconfigs"].([]any)
	if len(names) != 1 {
		t.Fatalf("got kubeconfigs %v", names)
	}
	for _, want := range []int{http.StatusOK, http.StatusGone} {
		response, err := c.PostForm(c.base+"/api/jobs/"+id+"/kubeconfig", url.Values{"identity": {names[0].(string)}})
		if err != nil {
			t.Fatal(err)
		}
		content, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != want || want == http.StatusOK && !strings.Contains(string(content), "token: token") {
			t.Errorf("got %d %s", response.StatusCode, content)
		}
	}
}

func TestStoppingUndoesAnUnconfirmedChange(t *testing.T) {
	c := start(t)
	c.call("POST", "/api/clusters/test/access", `{"action":"add-pipeline","tenant":"red","name":"gitlab"}`)
	c.waitFor(stateConfirm)
	c.stop()
	if content := c.read("tenants/red.yaml"); content != tenantYAML {
		t.Errorf("got %s", content)
	}
}

func TestFormFieldsKeepTheirWrittenOrder(t *testing.T) {
	c := start(t)
	response, err := c.Get(c.base + "/api/setup")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var setup struct {
		Operators []struct {
			Name   string          `json:"name"`
			Schema json.RawMessage `json:"schema"`
		} `json:"operators"`
	}
	if err := json.NewDecoder(response.Body).Decode(&setup); err != nil {
		t.Fatal(err)
	}
	for _, operator := range setup.Operators {
		if operator.Name == "traefik" {
			schema := string(operator.Schema)
			if strings.Index(schema, `"service"`) > strings.Index(schema, `"ingressClass"`) {
				t.Errorf("got %s", schema)
			}
			return
		}
	}
	t.Error("traefik is missing")
}

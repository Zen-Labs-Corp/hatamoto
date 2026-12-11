package webconf

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// validateInputs are the two layouts, with the export folder under dir.
func validateInputs(dir string) map[string]Input {
	root := filepath.Join(dir, "public")
	same, live := sameHostInput(), liveOriginInput()
	same.Root, live.Root = root, root
	return map[string]Input{"same host": same, "live origin": live}
}

// run executes a validator that only reads config: no network, no port bound.
func run(t *testing.T, env []string, name string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%s %v: %v\n%s", name, args, err, out)
	}
}

func TestCaddyValidate(t *testing.T) {
	t.Parallel()
	caddy, err := exec.LookPath("caddy")
	if err != nil {
		t.Skip("caddy not on PATH")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "public"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, in := range validateInputs(dir) {
		out, err := Generate(in)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, "Caddyfile")
		if err := os.WriteFile(file, []byte(out.Caddy), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Log(name)
		run(t, []string{"XDG_DATA_HOME=" + dir, "XDG_CONFIG_HOME=" + dir}, caddy, "validate", "--config", file, "--adapter", "caddyfile")
	}
}

// loopbackListen rewrites every `listen` directive to 127.0.0.1:port so that
// `nginx -t`, which binds its sockets, works without root. Comments are left alone.
func loopbackListen(conf string, port int) string {
	lines := strings.Split(conf, "\n")
	for i, l := range lines {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "listen ") {
			lines[i] = "\tlisten 127.0.0.1:" + strconv.Itoa(port) + ";"
		}
	}
	return strings.Join(lines, "\n")
}

func TestLoopbackListen(t *testing.T) {
	t.Parallel()
	in := "\tlisten 80;\n\tlisten [::]:443 ssl;\n\t# Add: listen 443 ssl;\n"
	want := "\tlisten 127.0.0.1:18080;\n\tlisten 127.0.0.1:18080;\n\t# Add: listen 443 ssl;\n"
	if got := loopbackListen(in, 18080); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestNginxConfig(t *testing.T) {
	t.Parallel()
	nginx, err := exec.LookPath("nginx")
	if err != nil {
		t.Skip("nginx not on PATH")
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "public"), 0o755); err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	for name, in := range validateInputs(dir) {
		out, err := Generate(in)
		if err != nil {
			t.Fatal(err)
		}
		conf := "pid " + dir + "/nginx.pid;\nerror_log " + dir + "/error.log;\nevents {}\nhttp {\n" +
			"access_log off;\n" +
			"client_body_temp_path " + dir + "/body;\nproxy_temp_path " + dir + "/proxy;\n" +
			"fastcgi_temp_path " + dir + "/fastcgi;\nuwsgi_temp_path " + dir + "/uwsgi;\nscgi_temp_path " + dir + "/scgi;\n" +
			loopbackListen(out.Nginx, port) + "}\n"
		file := filepath.Join(dir, "nginx.conf")
		if err := os.WriteFile(file, []byte(conf), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Log(name)
		run(t, nil, nginx, "-t", "-p", dir, "-c", file, "-e", dir+"/error.log")
	}
}

// apacheLoopback rewrites every <VirtualHost *:N> line to 127.0.0.1:port so
// that httpd -t binds nothing it may not, and comments out every top-level
// Listen line (the wrapper owns the listener). Comments are left alone.
func apacheLoopback(conf string, port int) string {
	lines := strings.Split(conf, "\n")
	for i, l := range lines {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "<VirtualHost ") {
			lines[i] = "<VirtualHost 127.0.0.1:" + strconv.Itoa(port) + ">"
		} else if strings.HasPrefix(l, "Listen ") {
			lines[i] = "# " + l
		}
	}
	return strings.Join(lines, "\n")
}

func TestApacheLoopback(t *testing.T) {
	t.Parallel()
	in := "Listen 8443\n<VirtualHost *:80>\n\t# use <VirtualHost *:443>\n</VirtualHost>\n<VirtualHost *:8080>\n"
	want := "# Listen 8443\n<VirtualHost 127.0.0.1:18080>\n\t# use <VirtualHost *:443>\n</VirtualHost>\n<VirtualHost 127.0.0.1:18080>\n"
	if got := apacheLoopback(in, 18080); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// apacheWrapper is a minimal httpd.conf around the vhosts: the modules they
// use, and every writable path under state.
func apacheWrapper(serverRoot, modDir, state, vhosts string, port int) string {
	var b strings.Builder
	b.WriteString("ServerRoot \"" + serverRoot + "\"\n")
	b.WriteString("PidFile \"" + state + "/httpd.pid\"\nErrorLog \"" + state + "/error.log\"\n")
	for _, m := range []string{"mpm_event", "unixd", "authz_core", "dir", "headers", "rewrite", "proxy", "proxy_http", "ssl"} {
		// Debian builds some of these in (mod_unixd): loading one is an error.
		b.WriteString("<IfModule !" + m + "_module>\nLoadModule " + m + "_module " + modDir + "/mod_" + m + ".so\n</IfModule>\n")
	}
	b.WriteString("ServerName localhost\nListen 127.0.0.1:" + strconv.Itoa(port) + "\n")
	b.WriteString(apacheLoopback(vhosts, port))
	return b.String()
}

// apacheDockerImage is the official image the vhost is checked in when no
// Apache is installed. It is pinned by digest and must equal HTTPD_DEFAULT in
// deploy/proxy/test-proxy-configs.sh (TestApacheDockerImageMatchesProxyScript).
const apacheDockerImage = "httpd:2.4.71@sha256:eef26a140e2817b6d9fa9b9eba883eb79b5a40032ca988503c8f7e40f90d0959"

// apacheMinDockerImage is the oldest Apache the generated config supports
// (2.4.52, see apache.go). Only TestApacheRequests uses it; the proxy script
// tests the current release alone (HTTPD_DEFAULT).
const apacheMinDockerImage = "httpd:2.4.52@sha256:b7907df5e39a98a087dec5e191e6624854844bc8d0202307428dd90b38c10140"

// TestApacheDockerImageMatchesProxyScript keeps the two httpd pins in step.
func TestApacheDockerImageMatchesProxyScript(t *testing.T) {
	t.Parallel()
	script, err := os.ReadFile("../../../deploy/proxy/test-proxy-configs.sh")
	if err != nil {
		t.Fatalf("cannot read the proxy test script (was it moved?): %v", err)
	}
	var pin string
	for _, l := range strings.Split(string(script), "\n") {
		if v, ok := strings.CutPrefix(l, "HTTPD_DEFAULT="); ok {
			pin = strings.Trim(strings.TrimSpace(v), `"'`)
			break
		}
	}
	if pin == "" {
		t.Fatal("no HTTPD_DEFAULT= line in deploy/proxy/test-proxy-configs.sh")
	}
	if pin != apacheDockerImage {
		t.Errorf("apacheDockerImage = %q, but test-proxy-configs.sh pins HTTPD_DEFAULT=%q", apacheDockerImage, pin)
	}
}

// dockerRun runs docker with a time limit and the config on stdin.
func dockerRun(timeout time.Duration, stdin string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = strings.NewReader(stdin)
	return cmd.CombinedOutput()
}

// TestApacheConfig runs httpd -t on both layouts: with a local Apache binary (not
// apachectl, which on some distributions ignores -f), else in
// a container (the config goes in on stdin, so a confined docker needs no
// mount). It skips when neither is there or the image cannot be fetched.
func TestApacheConfig(t *testing.T) {
	t.Parallel()
	port := freePort(t)
	dir := t.TempDir()
	layouts := validateInputs(dir)
	custom := layouts["live origin"]
	custom.Site, custom.Live = "https://example.com:8443", "https://live.example.com:8443"
	layouts["custom port"] = custom
	if err := os.MkdirAll(filepath.Join(dir, "public"), 0o755); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"apache2", "httpd"} {
		bin, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		modDir := ""
		for _, d := range []string{"/usr/lib/apache2/modules", "/usr/lib64/httpd/modules", "/usr/lib/httpd/modules", "/usr/local/apache2/modules"} {
			if _, err := os.Stat(filepath.Join(d, "mod_rewrite.so")); err == nil {
				modDir = d
				break
			}
		}
		if modDir == "" {
			continue
		}
		for layout, in := range layouts {
			out, err := Generate(in)
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, "httpd.conf")
			conf := apacheWrapper(filepath.Dir(modDir), modDir, dir, out.Apache, port)
			if err := os.WriteFile(file, []byte(conf), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Log(layout)
			run(t, nil, bin, "-t", "-f", file)
		}
		return
	}

	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("no apache2, httpd or docker on PATH")
	}
	if testing.Short() {
		t.Skip("docker run skipped in -short mode")
	}
	if _, err := dockerRun(30*time.Second, "", "image", "inspect", apacheDockerImage); err != nil {
		if out, err := dockerRun(120*time.Second, "", "pull", apacheDockerImage); err != nil {
			t.Skipf("docker cannot provide %s: %v\n%s", apacheDockerImage, err, out)
		}
	}
	const root = "/srv/hm/public"
	for layout, in := range layouts {
		in.Root = root
		out, err := Generate(in)
		if err != nil {
			t.Fatal(err)
		}
		conf := apacheWrapper("/usr/local/apache2", "/usr/local/apache2/modules", "/tmp", out.Apache, port)
		t.Log(layout)
		res, err := dockerRun(60*time.Second, conf, "run", "--rm", "-i", "--network", "none", apacheDockerImage,
			"sh", "-c", "mkdir -p "+root+" && cat > /tmp/hm.conf && httpd -t -f /tmp/hm.conf")
		t.Logf("%s", res)
		if err != nil {
			t.Errorf("httpd -t (%s): %v\n%s", layout, err, res)
		}
	}
}

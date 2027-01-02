package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/momoElbn/vramless/internal/app"
	"github.com/momoElbn/vramless/internal/remote"
)

// runHost runs `vramless host` with these arguments, without a real server.
func runHost(t *testing.T, h *harness, args ...string) (string, *app.Options, error) {
	t.Helper()
	var got *app.Options
	cmd := hostCmd(nil, h.env, func(_ context.Context, o app.Options) error { got = &o; return nil })
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), got, err
}

// A server that runs already: what `vramless host` finds in running.json.
func fakeRunning(t *testing.T, home string) *remote.HostState {
	t.Helper()
	st := &remote.HostState{On: true, Addresses: []string{"192.168.1.20", "100.101.102.103"}, Code: "ABCD-EFGH-JKMN-PQRS"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/running":
			mac := hmac.New(sha256.New, []byte("k"))
			_, _ = io.WriteString(mac, "vramless running "+r.URL.Query().Get("ask"))
			_, _ = io.WriteString(w, hex.EncodeToString(mac.Sum(nil)))
		case r.URL.Query().Get("key") == "k":
			w.WriteHeader(http.StatusSeeOther)
		case r.Method == http.MethodPut && r.URL.Path == "/api/app/host":
			_ = json.NewEncoder(w).Encode(st)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	data, _ := json.Marshal(app.Running{PID: 1, URL: srv.URL, Key: "k"})
	if err := os.MkdirAll(filepath.Join(home, ".vramless"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".vramless", "running.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestHostRunsWithoutAWindow(t *testing.T) {
	h := newHarness(t)
	_, o, err := runHost(t, h)
	if err != nil {
		t.Fatal(err)
	}
	if o == nil || !o.Headless || !o.LetIn || o.Open != nil || o.PickFolder != nil || o.AtLogin == nil {
		t.Errorf("a person's own run: %+v", o)
	}
	// The service lets others in only while the switch is on.
	log := filepath.Join(h.home, ".vramless", "host.log")
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		t.Fatal(err)
	}
	_, o, err = runHost(t, h, "--log-file", log)
	if err != nil || o == nil || !o.Headless || o.LetIn {
		t.Errorf("the service's run: %+v %v", o, err)
	}
	if _, _, err := runHost(t, h, "--install", "--uninstall"); err == nil {
		t.Error("--install and --uninstall together were taken")
	}
}

func TestHostInstallAndUninstall(t *testing.T) {
	h := newHarness(t)
	fakeRunning(t, h.home)
	out, _, err := runHost(t, h, "--install")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"192.168.1.20  at home", "100.101.102.103  anywhere", "ABCD-EFGH-JKMN-PQRS", "Settings"} {
		if !strings.Contains(out, want) {
			t.Errorf("--install doesn't say %q:\n%s", want, out)
		}
	}
	unit := filepath.Join(h.home, ".config", "systemd", "user", "vramless-host.service")
	if data, err := os.ReadFile(unit); err != nil || !strings.Contains(string(data), `"/opt/vramless/vramless" host --log-file `) {
		t.Errorf("the service: %s %v", data, err)
	}
	shelf := remote.NewShelf(filepath.Join(h.home, ".vramless"))
	if b, err := shelf.Get(); err != nil || !b.On {
		t.Errorf("after --install: %+v %v", b, err)
	}
	// Once more restarts nothing: tasks may be running.
	before := len(h.serviceCmds)
	if _, _, err := runHost(t, h, "--install"); err != nil || len(h.serviceCmds) != before {
		t.Errorf("a second --install ran %v, %v", h.serviceCmds[before:], err)
	}
	if out, _, err := runHost(t, h, "--uninstall"); err != nil || !strings.Contains(out, "can't use this one any more") {
		t.Errorf("--uninstall: %s %v", out, err)
	}
	if b, _ := shelf.Get(); b.On {
		t.Error("the switch is still on")
	}
	if _, err := os.Stat(unit); err == nil {
		t.Error("the service is still there")
	}
}

func TestHostCodeNeedsAServer(t *testing.T) {
	h := newHarness(t)
	if _, _, err := runHost(t, h, "--code"); err == nil || !strings.Contains(err.Error(), "--install") {
		t.Errorf("no server runs: %v", err)
	}
	st := fakeRunning(t, h.home)
	if out, _, err := runHost(t, h, "--code"); err != nil || !strings.Contains(out, st.Code) {
		t.Errorf("--code: %s %v", out, err)
	}
	st.Addresses, st.Problem = nil, "this computer isn't on a private network"
	if _, _, err := runHost(t, h, "--code"); err == nil || !strings.Contains(err.Error(), "private network") {
		t.Errorf("no network: %v", err)
	}
}

package agent

import (
	"context"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"
)

func validEnv() map[string]string {
	return map[string]string{
		"VRAMLESS_STACK": "dev", "VRAMLESS_REGION": "ca-central-1", "VRAMLESS_BUCKET": "b",
		"VRAMLESS_MODEL": "dev-tiny", "VRAMLESS_MODEL_REPO": testRepo, "VRAMLESS_MODEL_REVISION": testRevision,
		"VRAMLESS_IDLE_TIMEOUT": "15m", "VRAMLESS_MAX_UPTIME": "12h", "VRAMLESS_LOG_GROUP": testGroup,
		"VRAMLESS_API_KEY_PARAM": "/vramless/dev/api-key", "VRAMLESS_CERT_PARAM": "/vramless/dev/cert-sha256",
		"VRAMLESS_WEIGHTS_READY": "/run/vramless/weights-ready",
	}
}

func TestConfigFromEnv(t *testing.T) {
	env := validEnv()
	c, err := ConfigFromEnv(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if c.IdleTimeout != 15*time.Minute || c.MaxUptime != 12*time.Hour || c.ModelRevision != testRevision {
		t.Errorf("config = %+v", c)
	}
	for name := range env {
		missing := validEnv()
		delete(missing, name)
		if _, err := ConfigFromEnv(func(k string) string { return missing[k] }); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("without %s: %v", name, err)
		}
	}
	if c.ModelFiles != nil || c.ModelDir != "" {
		t.Errorf("files %q and dir %q without their variables", c.ModelFiles, c.ModelDir)
	}
	if c.EngineKeyFile != "" {
		t.Errorf("engine key file %q without its variable", c.EngineKeyFile)
	}
	env["VRAMLESS_MODEL_FILES"], env["VRAMLESS_MODEL_DIR"] = "Q4/*,MTP/*.gguf", "/opt/vramless/models"
	env["VRAMLESS_ENGINE_KEY_FILE"] = "/run/vramless/engine-key"
	if c, err := ConfigFromEnv(func(k string) string { return env[k] }); err != nil || len(c.ModelFiles) != 2 || c.ModelFiles[1] != "MTP/*.gguf" ||
		c.ModelDir != "/opt/vramless/models" || c.EngineKeyFile != "/run/vramless/engine-key" {
		t.Errorf("files %q, dir %q, key file %q, %v", c.ModelFiles, c.ModelDir, c.EngineKeyFile, err)
	}
	for name, bad := range map[string]string{"VRAMLESS_IDLE_TIMEOUT": "900", "VRAMLESS_MAX_UPTIME": "-1h", "VRAMLESS_MODEL_FILES": "Q4/[",
		"VRAMLESS_MODEL_DIR": "models", "VRAMLESS_ENGINE_KEY_FILE": "engine-key"} {
		env := validEnv()
		env[name] = bad
		if _, err := ConfigFromEnv(func(k string) string { return env[k] }); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s=%s: %v", name, bad, err)
		}
	}
}

// Without the key nothing may be served.
func TestRunNeedsTheKey(t *testing.T) {
	for _, params := range []map[string]string{{}, {"/vramless/dev/api-key": ""}} {
		md := imdsClient(t, &fakeIMDS{})
		instance, err := Identify(t.Context(), md)
		if err != nil {
			t.Fatal(err)
		}
		a, err := New(testConfig(t), Options{
			Instance: instance, IMDS: md, SSM: &fakeSSM{params: params}, ASG: &fakeASG{},
			Store: newFakeStore(), Logger: slog.New(slog.DiscardHandler),
		})
		if err != nil {
			t.Fatal(err)
		}
		ln, err := new(net.ListenConfig).Listen(context.Background(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Run(t.Context(), ln); err == nil || !strings.Contains(err.Error(), "api-key") {
			t.Errorf("Run with %v: %v", params, err)
		}
	}
}

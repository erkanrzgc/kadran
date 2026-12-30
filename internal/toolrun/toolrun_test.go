package toolrun

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEnvironmentLeavesTokensOut(t *testing.T) {
	for _, key := range []string{"VERCEL_TOKEN", "VERCEL_PROJECT_ID", "RAILWAY_TOKEN", "RAILWAY_API_TOKEN", "RAILWAY_PROJECT_ID"} {
		t.Setenv(key, "sentinel")
	}
	env := environment()
	if len(env) == 0 {
		t.Fatal("empty environment")
	}
	for _, entry := range env {
		if strings.Contains(entry, "sentinel") {
			t.Fatal("inherited", entry)
		}
	}
}

func TestValidHost(t *testing.T) {
	for host, want := range map[string]bool{
		"a.example.org": true, "localhost": false, "": false, "a.example.org:80": false,
		"user@a.example.org": false, "a.example.org/x": false, "-a.example.org": false,
	} {
		if ValidHost(host) != want {
			t.Fatal(host)
		}
	}
}

// Test ikilisi, araç yerine kendini çalıştırır. Değişken süzgeçten geçmeli.
const toolMode = "KADRAN_TOOLRUN_TEST"

func TestMain(m *testing.M) {
	switch os.Getenv(toolMode) {
	case "echo":
		if _, err := io.Copy(os.Stdout, os.Stdin); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	case "deaf":
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func asTool(t *testing.T, mode string) string {
	t.Helper()
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	before := EnvironmentKeys
	EnvironmentKeys = append(slices.Clone(before), toolMode)
	t.Cleanup(func() { EnvironmentKeys = before })
	t.Setenv(toolMode, mode)
	return path
}

func TestRunInputReachesTheTool(t *testing.T) {
	want := "a\"%PATH%\r\nş\n"
	res := RunInput(t.Context(), asTool(t, "echo"), []byte(want))
	if res.Err != nil || string(res.Out) != want {
		t.Fatalf("out %q, err %v", res.Out, res.Err)
	}
	res = Run(t.Context(), asTool(t, "echo"))
	if res.Err != nil || len(res.Out) != 0 {
		t.Fatalf("no input: out %q, err %v", res.Out, res.Err)
	}
}

// Girdiyi hiç okumayan araçta yazma boruda takılır; iptal yine de bitirmeli.
func TestRunInputCancelled(t *testing.T) {
	path := asTool(t, "deaf")
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	res := RunInput(ctx, path, make([]byte, 1<<20))
	if res.Err == nil || !res.Started {
		t.Fatalf("err %v, started %v", res.Err, res.Started)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("took %v", took)
	}
}

// npm'in kurduğu araç bir .cmd'dir: girdi cmd.exe üzerinden de aynen geçmeli.
func TestRunInputThroughABatchFile(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip(".cmd yalnız Windows'ta")
	}
	batch := filepath.Join(t.TempDir(), "tool.cmd")
	if err := os.WriteFile(batch, []byte("@\""+asTool(t, "echo")+"\" %*\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := "a\"%PATH%\"^&|\r\nş\n"
	res := RunInput(t.Context(), batch, []byte(want), "create", "--stdin-json")
	if res.Err != nil || string(res.Out) != want {
		t.Fatalf("out %q, err %v", res.Out, res.Err)
	}
}

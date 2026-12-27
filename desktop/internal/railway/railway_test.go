package railway

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/erkanrzgc/kadran/desktop/internal/toolrun"
)

const (
	projectID = "11111111-1111-4111-8111-111111111111"
	liveEnv   = "22222222-2222-4222-8222-222222222222"
	testEnv   = "33333333-3333-4333-8333-333333333333"
	serviceID = "44444444-4444-4444-8444-444444444444"
	deployID  = "55555555-5555-4555-8555-555555555555"
	oldID     = "66666666-6666-4666-8666-666666666666"
)

var webRef = Ref{projectID, liveEnv, serviceID}

const flags = " --project " + projectID + " --environment " + liveEnv + " --service " + serviceID

const projectsJSON = `[{"id":"` + projectID + `","name":"shop","deletedAt":null,"environments":{"edges":[
{"node":{"id":"` + liveEnv + `","name":"production","canAccess":true}},{"node":{"id":"` + testEnv + `","name":"staging","canAccess":true}}]}}]`
const servicesJSON = `[{"id":"` + serviceID + `","name":"web","status":"SUCCESS","url":"https://web.example.org","deploymentStopped":false,
"latestDeployment":{"id":"` + deployID + `","status":"SUCCESS","createdAt":"2026-12-26T23:57:33.210Z"}}]`
const deploymentsJSON = `[{"id":"` + oldID + `","status":"REMOVED","createdAt":"2026-12-25T10:00:00Z","meta":{"commitMessage":"old"}},
{"id":"` + deployID + `","status":"SUCCESS","createdAt":"2026-12-26T23:57:33.210Z","meta":{"commitMessage":"first\r\nsecret","commitAuthor":"private"}}]`
const logsJSON = `{"timestamp":"2026-12-26T23:57:33.210Z","level":"info","message":"\u001b[31mready\u001b[0m","req":{"token":"private"}}

{"timestamp":"2026-12-26T23:57:34Z","message":"done"}
`

func TestMain(m *testing.M) {
	if os.Getenv("FAKE_RW") == "1" {
		os.Exit(fakeCLI())
	}
	toolrun.EnvironmentKeys = append(toolrun.EnvironmentKeys, "FAKE_RW", "MODE")
	os.Exit(m.Run())
}

// failures, aracın hata metinleri: ilk ikisi ve son ikisi dışındakiler ölçülmüş ya da
// aracın içinden okunmuş metinlerdir.
var failures = map[string]string{
	"auth":    "Unauthorized. Please login with `railway login`",
	"expired": "Unauthorized. Please run `railway login` again.",
	"access":  "You do not have access to this resource.\n  → If you believe you have access, run `railway login` again and ensure the integration has access to this project.",
	"dns":     "error sending request: dns error: host not found",
	"odd":     "something private broke",
}

func fakeCLI() int {
	mode, line := os.Getenv("MODE"), strings.Join(os.Args[1:], " ")
	if text, ok := failures[mode]; ok {
		fmt.Fprintln(os.Stderr, text)
		return 1
	}
	switch line {
	case "list --json":
		fmt.Print(projectsJSON)
	case "service list --project " + projectID + " --environment " + liveEnv + " --json":
		fmt.Print(servicesJSON)
	case "service list --project " + projectID + " --environment " + testEnv + " --json":
		if mode == "partial" {
			fmt.Fprintln(os.Stderr, failures["access"])
			return 1
		}
		fmt.Print("[]")
	case "deployment list" + flags + " --limit 20 --json":
		fmt.Print(deploymentsJSON)
	case "logs" + flags + " --deployment --lines 200 --json":
		fmt.Print(logsJSON)
	case "redeploy" + flags + " --from-source --yes --json", "restart" + flags + " --yes --json":
		fmt.Print("{}")
	default:
		fmt.Fprintln(os.Stderr, "unexpected "+line)
		return 9
	}
	return 0
}

func install(t *testing.T, mode string) {
	t.Helper()
	self, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	in, e := os.Open(self)
	if e != nil {
		t.Fatal(e)
	}
	defer in.Close()
	dir, name := t.TempDir(), "railway"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	out, e := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY, 0o700)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = io.Copy(out, in); e != nil {
		t.Fatal(e)
	}
	if e = out.Close(); e != nil {
		t.Fatal(e)
	}
	t.Setenv("FAKE_RW", "1")
	t.Setenv("MODE", mode)
	t.Setenv("PATH", dir)
}

func TestServices(t *testing.T) {
	install(t, "")
	list, e := Services(t.Context())
	if e != nil || list.Incomplete || len(list.Services) != 1 {
		t.Fatal(list, e)
	}
	want := Service{Key: projectID + "/" + liveEnv + "/" + serviceID, Name: "web", Project: "shop", Environment: "production",
		Address: "web.example.org", State: "SUCCESS", DeployedAt: 1798329453210, DeploymentID: deployID, Ref: webRef}
	if list.Services[0] != want {
		t.Fatalf("%+v", list.Services[0])
	}
	if s, e := Current(t.Context(), want); e != nil || s != want {
		t.Fatal(s, e)
	}
	renamed := want
	renamed.Project, renamed.Environment = "old", "staging"
	if s, e := Current(t.Context(), renamed); e != nil || s != want {
		t.Fatal("old names kept", s, e)
	}
	gone := want
	gone.Ref.Service = oldID
	if _, e := Current(t.Context(), gone); !errors.Is(e, ErrStale) {
		t.Fatal(e)
	}
	gone = want
	gone.Ref.Environment = oldID
	if _, e := Current(t.Context(), gone); !errors.Is(e, ErrStale) {
		t.Fatal(e)
	}
}

func TestUnreadableEnvironmentIsReported(t *testing.T) {
	install(t, "partial")
	list, e := Services(t.Context())
	if e != nil || !list.Incomplete || len(list.Services) != 1 {
		t.Fatal(list, e)
	}
}

func TestDeploymentsAndLogs(t *testing.T) {
	install(t, "")
	rows, e := Deployments(t.Context(), webRef)
	if e != nil || len(rows) != 2 || rows[0].ID != deployID || rows[0].CommitMessage != "first" {
		t.Fatal(rows, e)
	}
	lines, e := Logs(t.Context(), webRef)
	if e != nil || len(lines) != 2 || lines[0].Message != "[31mready[0m" || lines[1].Message != "done" {
		t.Fatalf("%+v %v", lines, e)
	}
}

func TestFailures(t *testing.T) {
	for mode, want := range map[string][2]error{
		"":        {nil, nil},
		"auth":    {ErrNotSignedIn, ErrNotSignedIn},
		"expired": {ErrNotSignedIn, ErrNotSignedIn},
		"access":  {ErrFailed, ErrRefused},
		"dns":     {ErrFailed, ErrUnknown},
		"odd":     {ErrFailed, ErrUnknown},
	} {
		t.Run(mode, func(t *testing.T) {
			install(t, mode)
			if _, e := Services(t.Context()); !errors.Is(e, want[0]) {
				t.Fatal("read", e)
			}
			if e := DeployLatest(t.Context(), webRef); !errors.Is(e, want[1]) {
				t.Fatal("deploy", e)
			}
			if e := Restart(t.Context(), webRef); !errors.Is(e, want[1]) {
				t.Fatal("restart", e)
			}
		})
	}
	t.Setenv("PATH", t.TempDir())
	if _, e := Services(t.Context()); !errors.Is(e, ErrNotInstalled) {
		t.Fatal(e)
	}
}

func TestIncompleteReferenceNeverRuns(t *testing.T) {
	install(t, "")
	for _, ref := range []Ref{{}, {projectID, liveEnv, ""}, {"", liveEnv, serviceID}, {projectID, "", serviceID}, {projectID, liveEnv, "--help"}} {
		if e := DeployLatest(t.Context(), ref); !errors.Is(e, ErrInvalid) {
			t.Fatal(ref, e)
		}
		if e := Restart(t.Context(), ref); !errors.Is(e, ErrInvalid) {
			t.Fatal(ref, e)
		}
		if _, e := Logs(t.Context(), ref); !errors.Is(e, ErrInvalid) {
			t.Fatal(ref, e)
		}
		if _, e := Deployments(t.Context(), ref); !errors.Is(e, ErrInvalid) {
			t.Fatal(ref, e)
		}
	}
}

func TestStrangeRowsAreNotHidden(t *testing.T) {
	at := place{projectID, "shop", liveEnv, "production"}
	for name, row := range map[string]string{
		"id":    `[{"id":"--help","name":"web"}]`,
		"name":  `[{"id":"` + serviceID + `","name":"a\u202eb"}]`,
		"state": `[{"id":"` + serviceID + `","name":"web","status":"<b>"}]`,
		"time":  `[{"id":"` + serviceID + `","name":"web","latestDeployment":{"id":"` + deployID + `","createdAt":"x"}}]`,
	} {
		if list, e := parseServices([]byte(row), at); e != nil || !list.Incomplete || len(list.Services) != 0 {
			t.Fatal(name, list, e)
		}
	}
	for _, body := range []string{"", "null", "{}", `{"error":"x"}`} {
		if _, e := parseServices([]byte(body), at); !errors.Is(e, ErrResponse) {
			t.Fatal(body, e)
		}
		if _, _, e := parsePlaces([]byte(body)); !errors.Is(e, ErrResponse) {
			t.Fatal(body, e)
		}
	}
	for raw, want := range map[string]string{
		"https://a.example.org": "a.example.org", "a.example.org": "a.example.org", "": "",
		"http://a.example.org": "", "javascript:alert(1)": "", "https://user@a.example.org": "", "https://a.example.org:8443": "",
	} {
		if got := host(raw); got != want {
			t.Fatal(raw, got)
		}
	}
}

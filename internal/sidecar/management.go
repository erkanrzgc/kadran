package sidecar

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/erkanrzgc/kadran/internal/catalog"
	"github.com/erkanrzgc/kadran/internal/catalog/address"
	"github.com/erkanrzgc/kadran/internal/client"
	"github.com/erkanrzgc/kadran/internal/imageapp"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

const maxDesktopOutput = 512 << 10

// Kuyruk ve konteyner işlemleri için pay. Açılış ayrıca hesaplanır.
const lifecycleTimeout = 4 * time.Minute

var desktopAppID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
var desktopRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,254}$`)

// fullSHA, tam commit özeti: ref buna uyuyorsa dal değil commit'tir.
var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

type managementParams struct {
	Enabled      *bool           `json:"enabled,omitempty"`
	Engine       string          `json:"engine,omitempty"`
	Target       string          `json:"target"`
	AppID        string          `json:"app_id,omitempty"`
	Ref          string          `json:"ref,omitempty"`
	Confirmation string          `json:"confirmation,omitempty"`
	Tail         uint32          `json:"tail,omitempty"`
	Spec         json.RawMessage `json:"spec,omitempty"`
	Update       json.RawMessage `json:"update,omitempty"`
	GitHost      string          `json:"git_host,omitempty"`
	GitOwner     string          `json:"git_owner,omitempty"`
	GitRepo      string          `json:"git_repo,omitempty"`
	GitBranch    string          `json:"git_branch,omitempty"`
}

// Every method has its own field whitelist; unknown fields never reach SSH.
func decodeManagement(method string, params json.RawMessage) (managementParams, error) {
	var p managementParams
	if len(params) == 0 || bytes.Equal(bytes.TrimSpace(params), []byte("null")) {
		return p, errors.New("params object is required")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(params, &fields); err != nil {
		return p, err
	}
	allowed := map[string]bool{"target": true}
	switch method {
	case "databases.backups":
		allowed["engine"] = true
		allowed["app_id"] = true
	case "apps.get":
		allowed["app_id"] = true
	case "apps.inspect":
		allowed["git_host"], allowed["git_owner"], allowed["git_repo"], allowed["git_branch"] = true, true, true, true
	case "apps.create":
		allowed["spec"] = true
	case "apps.autoDeploy":
		allowed["app_id"] = true
		allowed["enabled"] = true
	case "apps.update":
		allowed["app_id"] = true
		allowed["update"] = true
	case "apps.deploy":
		allowed["app_id"] = true
		allowed["ref"] = true
	case "apps.delete", "apps.rollback":
		allowed["app_id"] = true
		allowed["confirmation"] = true
	case "apps.logs":
		allowed["app_id"] = true
		allowed["tail"] = true
	}
	for field := range fields {
		if !allowed[field] {
			return p, fmt.Errorf("unknown parameter %q", field)
		}
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return p, err
	}
	if strings.TrimSpace(p.Target) == "" {
		return p, errors.New("target is required")
	}
	if method == "databases.backups" && (!desktopAppID.MatchString(p.AppID) || (p.Engine != "db" && p.Engine != "redis")) {
		return p, errors.New("invalid database parameters")
	}
	if method == "apps.inspect" {
		return p, validRepository(p)
	}
	if method != "apps.overview" && method != "apps.backups" && method != "apps.list" && method != "apps.create" && strings.HasPrefix(method, "apps.") && !desktopAppID.MatchString(p.AppID) {
		return p, errors.New("invalid app_id")
	}
	if method == "apps.deploy" && p.Ref != "" && !desktopRef.MatchString(p.Ref) {
		return p, errors.New("invalid branch, tag or full commit")
	}
	if (method == "apps.delete" || method == "apps.rollback") && p.Confirmation != p.AppID {
		return p, errors.New("confirmation must match app_id exactly")
	}
	if method == "apps.logs" && (p.Tail < 1 || p.Tail > 10000) {
		return p, errors.New("tail must be 1-10000")
	}
	if method == "apps.create" {
		var spec kadranv1.AppSpec
		if len(p.Spec) == 0 || string(p.Spec) == "null" {
			return p, errors.New("spec is required")
		}
		if err := protojson.Unmarshal(p.Spec, &spec); err != nil {
			return p, errors.New("invalid app spec")
		}
		if !desktopAppID.MatchString(spec.AppId) {
			return p, errors.New("invalid app_id")
		}
	}
	if method == "apps.autoDeploy" && p.Enabled == nil {
		return p, errors.New("enabled is required")
	}
	if method == "apps.update" {
		var update kadranv1.UpdateAppRequest
		if len(p.Update) == 0 || string(p.Update) == "null" {
			return p, errors.New("update is required")
		}
		if err := protojson.Unmarshal(p.Update, &update); err != nil {
			return p, errors.New("invalid app update")
		}
		if update.AppId != "" {
			return p, errors.New("app_id must be outside update")
		}
	}
	return p, nil
}

func (d *Dispatcher) dispatchManagement(ctx context.Context, method string, params json.RawMessage) (any, *Error) {
	p, err := decodeManagement(method, params)
	if err != nil {
		return nil, &Error{Code: CodeInvalidParams, Message: err.Error()}
	}
	timeout := d.deps.CallTimeout
	switch method {
	case "apps.deploy", "apps.rollback":
		// Sekiz parça ve iki uygulama kapısı için üst sınır.
		timeout = 7 * time.Hour
	case "apps.delete":
		timeout = lifecycleTimeout
	case "apps.inspect":
		timeout = inspectTimeout
	case "backups.create":
		timeout = 90 * time.Second
	}
	return d.withConnTimeout(ctx, params, timeout, func(ctx context.Context, conn *client.Client) (any, error) {
		rpc := conn.RPC()
		var app *kadranv1.AppSpec
		if method == "apps.deploy" || method == "apps.rollback" {
			lookup, done := context.WithTimeout(ctx, d.deps.CallTimeout)
			info, err := rpc.GetApp(lookup, &kadranv1.GetAppRequest{AppId: p.AppID, ReleaseLimit: 1})
			done()
			if err != nil {
				return nil, err
			}
			app = info.GetApp().GetSpec()
			build := method == "apps.deploy"
			base := lifecycleTimeout
			if build {
				base = 10 * time.Minute
			}
			run, stop := context.WithTimeout(ctx, base+client.StartBudget(app, build))
			defer stop()
			ctx = run
		}
		switch method {
		case "databases.list":
			return listDatabases(ctx, rpc)
		case "databases.backups":
			return listDatabaseBackups(ctx, rpc, p)
		case "apps.backups":
			return listAppBackups(ctx, rpc)
		case "apps.inspect":
			return inspectBuild(ctx, rpc, p)
		case "apps.overview":
			return appsOverview(ctx, rpc)
		case "apps.list":
			resp, err := rpc.ListApps(ctx, &kadranv1.ListAppsRequest{})
			if err != nil {
				return nil, err
			}
			return ProtoToJSON(resp)
		case "apps.get":
			resp, err := rpc.GetApp(ctx, &kadranv1.GetAppRequest{AppId: p.AppID, ReleaseLimit: 100})
			if err != nil {
				return nil, err
			}
			return ProtoToJSON(resp)
		case "apps.create":
			var spec kadranv1.AppSpec
			if err := protojson.Unmarshal(p.Spec, &spec); err != nil {
				return nil, errors.New("invalid app spec")
			}
			if spec.GetImage() != "" {
				return d.createFromImage(ctx, rpc, &spec)
			}
			resp, err := rpc.CreateApp(ctx, &kadranv1.CreateAppRequest{Spec: &spec})
			if err != nil {
				return nil, err
			}
			if spec.GetBuild().GetAuto() && !resp.GetApp().GetSpec().GetBuild().GetAuto() {
				return nil, errors.New(errBuildNotSaved)
			}
			return ProtoToJSON(resp)
		case "apps.autoDeploy":
			resp, err := rpc.SetAutoDeploy(ctx, &kadranv1.SetAutoDeployRequest{AppId: p.AppID, Enabled: *p.Enabled})
			if err != nil {
				return nil, err
			}
			return ProtoToJSON(resp)
		case "apps.update":
			var update kadranv1.UpdateAppRequest
			if err := protojson.Unmarshal(p.Update, &update); err != nil {
				return nil, errors.New("invalid app update")
			}
			update.AppId = p.AppID
			if err := imageapp.PrepareUpdate(ctx, d.registry(), rpc, &update); err != nil {
				return nil, err
			}
			if _, err := address.Move(ctx, rpc, &update); err != nil {
				return nil, err
			}
			resp, err := rpc.UpdateApp(ctx, &update)
			if err != nil {
				return nil, err
			}
			if err := imageapp.Applied(&update, resp.GetApp().GetSpec()); err != nil {
				return nil, err
			}
			return ProtoToJSON(resp)
		case "apps.delete":
			resp, err := rpc.DeleteApp(ctx, &kadranv1.DeleteAppRequest{AppId: p.AppID})
			if err != nil {
				return nil, err
			}
			return ProtoToJSON(resp)
		case "apps.rollback":
			resp, err := rpc.Rollback(ctx, &kadranv1.RollbackRequest{AppId: p.AppID})
			if err != nil {
				return nil, err
			}
			return ProtoToJSON(resp)
		case "apps.deploy":
			if app.GetImage() != "" {
				return d.deployImage(ctx, rpc, app, p.Ref)
			}
			commit, branch := "", p.Ref
			if fullSHA.MatchString(p.Ref) {
				commit, branch = p.Ref, ""
			}
			// Mağaza uygulamasında dal seçilmez: çalışan sürüm yeniden dağıtılır.
			if _, fromStore := catalog.FromSource(app.GetGitHost(), app.GetGitOwner(), app.GetGitRepo(), app.GetGitBranch(), app.GetDockerfilePath()); fromStore && branch == catalog.GitBranch {
				branch = ""
			}
			if d.deps.ResolveCommit == nil {
				return nil, errors.New("commit resolution is not available")
			}
			sha, err := d.deps.ResolveCommit(ctx, rpc, p.AppID, commit, branch)
			if err != nil {
				return nil, err
			}
			stream, err := rpc.Deploy(ctx, &kadranv1.DeployRequest{AppId: p.AppID, CommitSha: sha})
			if err != nil {
				return nil, err
			}
			return collectDesktopDeploy(stream.Recv)
		case "apps.logs":
			stream, err := rpc.StreamLogs(ctx, &kadranv1.StreamLogsRequest{AppId: p.AppID, TailLines: p.Tail, Follow: false})
			if err != nil {
				return nil, err
			}
			var output boundedOutput
			for {
				msg, err := stream.Recv()
				if errors.Is(err, io.EOF) {
					return map[string]any{"output": output.String(), "truncated": output.truncated}, nil
				}
				if err != nil {
					return nil, err
				}
				output.Write(msg.Data)
			}
		case "alarms.list":
			resp, err := rpc.ListAlarms(ctx, &kadranv1.ListAlarmsRequest{})
			if err != nil {
				return nil, err
			}
			return ProtoToJSON(resp)
		case "backups.list":
			resp, err := rpc.ListBackups(ctx, &kadranv1.ListBackupsRequest{})
			if err != nil {
				return nil, err
			}
			return ProtoToJSON(resp)
		case "backups.create":
			resp, err := rpc.CreateBackup(ctx, &kadranv1.CreateBackupRequest{})
			if err != nil {
				return nil, err
			}
			return ProtoToJSON(resp)
		}
		return nil, errors.New("unknown management method")
	})
}

type desktopDeployResult struct {
	ReleaseID string `json:"release_id"`
	ImageID   string `json:"image_id"`
	Output    string `json:"output"`
	Truncated bool   `json:"truncated"`
}

func collectDesktopDeploy(recv func() (*kadranv1.DeployResponse, error)) (desktopDeployResult, error) {
	var result desktopDeployResult
	var output boundedOutput
	accepted, succeeded := false, false
	for {
		msg, err := recv()
		if errors.Is(err, io.EOF) {
			if !succeeded {
				return result, errors.New("deploy ended without final success; check release history before retrying")
			}
			result.Output, result.Truncated = output.String(), output.truncated
			return result, nil
		}
		if err != nil {
			return result, err
		}
		if msg == nil || succeeded {
			return result, errors.New("invalid deploy event sequence")
		}
		switch event := msg.Event.(type) {
		case *kadranv1.DeployResponse_Accepted:
			if accepted || event.Accepted == nil || event.Accepted.ReleaseId == "" {
				return result, errors.New("invalid deploy acceptance")
			}
			accepted = true
			result.ReleaseID = event.Accepted.ReleaseId
		case *kadranv1.DeployResponse_Output:
			if !accepted || event.Output == nil {
				return result, errors.New("deploy output before acceptance")
			}
			output.Write(event.Output.Data)
		case *kadranv1.DeployResponse_Succeeded:
			if !accepted || event.Succeeded == nil || event.Succeeded.ReleaseId != result.ReleaseID || event.Succeeded.ImageId == "" {
				return result, errors.New("invalid deploy success")
			}
			succeeded = true
			result.ImageID = event.Succeeded.ImageId
		default:
			return result, errors.New("unknown deploy event")
		}
	}
}

type boundedOutput struct {
	buf       []byte
	truncated bool
}

func (out *boundedOutput) Write(data []byte) {
	remaining := maxDesktopOutput - len(out.buf)
	if len(data) > remaining {
		data = data[:remaining]
		out.truncated = true
	}
	out.buf = append(out.buf, data...)
}
func (out *boundedOutput) String() string {
	data := out.buf
	for len(data) > 0 && !utf8.Valid(data) { // Strip a split trailing rune; replace other invalid bytes without growing the wire unbounded.
		if len(data) > maxDesktopOutput-utf8.UTFMax {
			data = data[:len(data)-1]
			continue
		}
		return strings.ToValidUTF8(string(data), "?")
	}
	return string(data)
}

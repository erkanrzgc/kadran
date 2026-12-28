package cli

import (
	"context"
	"fmt"
	"time"

	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func (c *cli) runAutoDeploy(ctx context.Context, args []string) int {
	const usage = "usage: kadran app auto-deploy on|off <app> [target]"
	fs := c.newFlagSet("app auto-deploy")
	defaults := fs.Usage
	fs.Usage = func() {
		defaults()
		fmt.Fprintln(fs.Output(), "  kadran app auto-deploy on|off <app> [target]")
		fmt.Fprintln(fs.Output(), "  on records the current branch tip. Future pushes can run code on the server.")
	}
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() < 2 || fs.NArg() > 3 || (fs.Arg(0) != "on" && fs.Arg(0) != "off") {
		return c.argCountError(usage)
	}
	enabled := fs.Arg(0) == "on"
	if enabled {
		fmt.Fprintln(c.stderr, "WARNING: anyone who can push to this branch can run code on the server. Only future pushes will deploy.")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	conn, _, err := c.connect(ctx, fs.Arg(2))
	if err != nil {
		return c.fail(err)
	}
	defer func() { _ = conn.Close() }()
	resp, err := conn.RPC().SetAutoDeploy(ctx, &kadranv1.SetAutoDeployRequest{AppId: fs.Arg(1), Enabled: enabled})
	if err != nil {
		return c.fail(fmt.Errorf("app auto-deploy: %w", err))
	}
	fmt.Fprintf(c.stdout, "%s auto-deploy: %s\n", fs.Arg(1), autoDeployText(resp.GetAutoDeploy()))
	return ExitOK
}

func autoDeployText(a *kadranv1.AutoDeploy) string {
	if a == nil {
		return "unknown (older server)"
	}
	state := "off"
	switch {
	case a.GetPaused():
		state = "paused (branch changed from " + a.GetBranch() + "). Turn on again to use the current branch."
	case a.GetEnabled():
		state = "on (" + a.GetBranch() + ")"
	}
	if at := a.GetCheckedAt(); at != nil && a.GetEnabled() {
		state += "\n    Checked: " + at.AsTime().Format(time.RFC3339) + " " + a.GetSeenSha()
		if a.GetCheckError() != "" {
			state += " " + a.GetCheckError()
		}
	}
	if a.GetOutcome() != "" {
		state += "\n    Last attempt: "
		if at := a.GetAttemptedAt(); at != nil {
			state += at.AsTime().Format(time.RFC3339) + " "
		}
		state += a.GetAttemptSha() + " " + a.GetReleaseId() + " " + a.GetOutcome() + " " + a.GetDetail()
	}
	return state
}

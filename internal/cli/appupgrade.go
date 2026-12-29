package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/erkanrzgc/kadran/internal/catalog"
	"github.com/erkanrzgc/kadran/internal/gitref"
	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"google.golang.org/protobuf/proto"
)

func storeRecipe(spec *v1.AppSpec) (catalog.App, bool) {
	if spec.GetImage() != "" {
		return catalog.App{}, false
	}
	return catalog.FromSource(spec.GetGitHost(), spec.GetGitOwner(), spec.GetGitRepo(), spec.GetGitBranch(), spec.GetDockerfilePath())
}

func (c *cli) upgradeApp(ctx context.Context, rpc v1.KadranServiceClient, id string) error {
	resp, err := rpc.GetApp(ctx, &v1.GetAppRequest{AppId: id})
	if err != nil {
		return err
	}
	spec := resp.GetApp().GetSpec()
	recipe, ok := storeRecipe(spec)
	if !ok {
		return errors.New("only apps installed from the store can be upgraded")
	}
	for _, r := range resp.GetReleases() {
		if r.GetReleaseId() == resp.GetActiveReleaseId() && gitref.FullSHA.MatchString(r.GetCommitSha()) {
			return c.upgradeRecipe(ctx, rpc, spec, recipe, r.GetCommitSha())
		}
	}
	return errors.New("cannot identify the live commit, deploy the app first")
}

func (c *cli) upgradeRecipe(ctx context.Context, rpc v1.KadranServiceClient, spec *v1.AppSpec, recipe catalog.App, old string) error {
	fmt.Fprintf(c.stdout, "%s: live %s, store %s\n", recipe.Name, old, recipe.Commit)
	if old == recipe.Commit {
		fmt.Fprintln(c.stdout, "Already up to date.")
		return nil
	}
	id := spec.GetAppId()
	settings := recipe.Settings(spec.GetDomain(), nil)
	for key := range spec.GetEnv() {
		delete(settings.App, key)
	}
	// Tarif yeni bir disk istiyorsa bağlanmadan dağıtmak veriyi konteynerde bırakırdı.
	var disks []*v1.AppVolume
	var diskNames []string
	for _, v := range recipeVolumes(recipe.Volumes) {
		if !slices.ContainsFunc(spec.GetVolumes(), func(have *v1.AppVolume) bool { return have.GetName() == v.Name }) {
			disks, diskNames = append(disks, v), append(diskNames, v.Name)
		}
	}
	backup, err := c.backupApp(ctx, rpc, id)
	if err != nil {
		return err
	}
	if backup.CommitSha != old {
		return errors.New("the live version changed during backup, retry the upgrade")
	}
	req := &v1.UpdateAppRequest{AppId: id, Env: settings.App, HealthPath: proto.String(recipe.Health), Volumes: disks, StartSeconds: proto.Uint32(recipe.StartSeconds), StopFirst: proto.Bool(recipe.StopFirst())}
	if _, err = rpc.UpdateApp(ctx, req); err != nil {
		return fmt.Errorf("cannot save the recipe: %w", err)
	}
	if err = c.deployRecipe(ctx, rpc, id, recipe.Commit); err == nil {
		return nil
	}

	fmt.Fprintf(c.stderr, "Upgrade failed. Recovering commit %s and backup %s…\n", old, backup.Name)
	repair, cancel := context.WithTimeout(context.WithoutCancel(ctx), 6*time.Hour)
	defer cancel()
	undo := &v1.UpdateAppRequest{AppId: id, EnvRemove: sortedKeys(settings.App), HealthPath: proto.String(spec.GetHealthPath()), VolumeRemove: diskNames, StartSeconds: spec.StartSeconds, StopFirst: spec.StopFirst}
	_, updateErr := rpc.UpdateApp(repair, undo)
	deployErr := c.deployRecipe(repair, rpc, id, old)
	restoreErr := c.restoreApp(repair, rpc, id, backup.Name)
	if deployErr != nil && restoreErr == nil {
		deployErr = c.deployRecipe(repair, rpc, id, old)
	}
	if rollback := errors.Join(updateErr, deployErr, restoreErr); rollback != nil {
		return fmt.Errorf("upgrade failed (%w), recovery incomplete: %w", err, rollback)
	}
	return fmt.Errorf("upgrade failed, recovered %s from %s: %w", old, backup.Name, err)
}

func (c *cli) deployRecipe(ctx context.Context, rpc v1.KadranServiceClient, id, commit string) error {
	stream, err := rpc.Deploy(ctx, &v1.DeployRequest{AppId: id, CommitSha: commit})
	if err != nil {
		return err
	}
	if err := c.readDeployment(stream, ""); err != nil {
		return fmt.Errorf("deployment of %s failed: %w", commit, err)
	}
	return nil
}

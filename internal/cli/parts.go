package cli

import (
	"errors"
	"fmt"
	"io"
	"os"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	v1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
)

func readParts(path string) (*v1.AppParts, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cannot open the parts file: %w", err)
	}
	defer f.Close()
	const limit = 4 << 20
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("cannot read the parts file: %w", err)
	}
	var parts v1.AppParts
	// JSON ayrıştırma hatası ortam değerlerini ve parolaları içerebilir.
	if len(b) > limit || protojson.Unmarshal(b, &parts) != nil || len(parts.Items) == 0 {
		return nil, errors.New("invalid parts file: expected AppParts JSON with a nonempty items array (max 4 MiB)")
	}
	return &parts, nil
}

func checkParts(want, got *v1.AppSpec) error {
	requested := want.GetParts().GetItems()
	if len(requested) == 0 {
		return nil
	}
	saved := got.GetParts().GetItems()
	err := errors.New("the server did not save all requested parts. Upgrade the server and recreate the app before deploying")
	if len(saved) != len(requested) {
		return err
	}
	for i, p := range requested {
		if p.GetName() != saved[i].GetName() || !proto.Equal(p.GetSource(), saved[i].GetSource()) {
			return err
		}
	}
	return nil
}

func (c *cli) printParts(resp *v1.GetAppResponse) {
	status := map[string]string{}
	for _, s := range resp.GetParts() {
		label := "stopped"
		if s.GetRunning() {
			label = "running"
		} else if s.GetDetail() != "" {
			label = s.GetDetail()
		}
		status[s.GetName()] = label
	}
	for _, p := range resp.GetApp().GetSpec().GetParts().GetItems() {
		state := status[p.GetName()]
		if state == "" {
			state = "unknown"
		}
		fmt.Fprintf(c.stdout, "  Part     : %s:%d (%s)\n", p.GetName(), p.GetPort(), state)
	}
}

func redactApp(spec *v1.AppSpec) {
	hideEnvValues(spec.GetEnv())
	for _, p := range spec.GetParts().GetItems() {
		hideEnvValues(p.GetEnv())
	}
}

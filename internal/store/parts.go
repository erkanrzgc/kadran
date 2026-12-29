package store

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
)

type AppPart struct {
	Name                   string
	DockerfilePath         string
	Port                   uint32
	MemoryBytes            uint64
	CPUMillis, BlkioWeight uint32
	Env                    map[string]string
	Volumes                []VolumeMount
}

type PartState struct {
	Index     uint32
	CommitSHA string
	Hash      string
}

func (s *Store) sealParts(id string, parts []AppPart) ([]AppPart, string, error) {
	out := make([]AppPart, len(parts))
	for i, p := range parts {
		sealed, err := s.sealEnv(id, maps.Clone(p.Env))
		if err != nil {
			return nil, "", err
		}
		p.Env = sealed
		p.Volumes = sortedVolumes(p.Volumes)
		out[i] = p
	}
	raw, err := json.Marshal(out)
	return out, string(raw), err
}

// Tüm parçaların etkin kopyasını tek yazmayla değiştirir.
func (s *Store) SetPartStates(ctx context.Context, id string, states map[string]PartState) error {
	raw, err := json.Marshal(states)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, "UPDATE apps SET part_states_json=? WHERE id=?", string(raw), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return errors.New("part state not saved")
	}
	return err
}

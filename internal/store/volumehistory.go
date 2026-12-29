package store

import (
	"context"
	"encoding/json"
)

func (p AppPart) VolumeNames() []string {
	var names []string
	for _, v := range p.Volumes {
		names = append(names, p.Name+"-"+v.Name)
	}
	return names
}

// VolumeNames, istenen tanımın bütün hacim adlarını döndürür.
func (app App) VolumeNames() []string {
	var names []string
	for _, v := range app.Volumes {
		names = append(names, v.Name)
	}
	for _, p := range app.Parts {
		names = append(names, p.VolumeNames()...)
	}
	return names
}

// İlk bağlamadan önce kaydederiz. Yarım kalan kurulum da veri bırakabilir.
func (s *Store) RememberVolumes(ctx context.Context, app App) error {
	names := app.VolumeNames()
	if len(names) == 0 {
		return nil
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT OR IGNORE INTO volume_history SELECT ?, value FROM json_each(?)", app.ID, string(raw))
	return err
}

func (s *Store) VolumeUsed(ctx context.Context, id, name string) (bool, error) {
	var used bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM volume_history WHERE app_id=? AND name=?)", id, name).Scan(&used)
	return used, err
}

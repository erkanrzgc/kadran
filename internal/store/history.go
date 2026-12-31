package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// TrafficHour, bir saatte gelen istekler. Covered ölçülen saniye sayısıdır: az
// istek ile ölçülmemiş zaman ancak onunla ayrılır.
type TrafficHour struct {
	Hour                      int64
	Requests, Errors, Covered uint64
}

// HostSample, hostun bir andaki ölçümü; nil alan "ölçülemedi" demektir. Hızlar
// önceki ölçümden bu yana saniye başına bayttır.
type HostSample struct {
	At                      int64
	CPUPermille             *uint64
	MemoryUsed, MemoryTotal *uint64
	DiskUsed, DiskTotal     *uint64
	RxRate, TxRate          *uint64
}

// TrafficMark, uygulamanın son sayılan saniyesi; hiç sayılmadıysa 0.
func (s *Store) TrafficMark(ctx context.Context, appID string) (int64, error) {
	var at int64
	err := s.db.QueryRowContext(ctx, `SELECT counted_unix FROM traffic_marks WHERE app_id = ?`, appID).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("could not read the traffic mark of %s: %w", appID, err)
	}
	return at, nil
}

// AddTraffic, saatleri var olanlara ekler ve işareti aynı işlemde ilerletir:
// yarıda kalan yazma aynı saniyeleri iki kez saydırmaz.
func (s *Store) AddTraffic(ctx context.Context, appID string, mark int64, hours []TrafficHour) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("could not write traffic of %s: %w", appID, err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, h := range hours {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO traffic_hours (app_id, hour_unix, requests, errors, covered) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (app_id, hour_unix) DO UPDATE SET
				requests = requests + excluded.requests,
				errors = errors + excluded.errors,
				covered = MIN(3600, covered + excluded.covered)`,
			appID, h.Hour, h.Requests, h.Errors, h.Covered); err != nil {
			return fmt.Errorf("could not write traffic of %s: %w", appID, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO traffic_marks (app_id, counted_unix) VALUES (?, ?)
		ON CONFLICT (app_id) DO UPDATE SET counted_unix = excluded.counted_unix`, appID, mark); err != nil {
		return fmt.Errorf("could not write the traffic mark of %s: %w", appID, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("could not write traffic of %s: %w", appID, err)
	}
	return nil
}

// TrafficHours, since'ten beri saatler, eskiden yeniye. appID boşsa uygulamalar
// toplanır; Covered o zaman en çok ölçülen uygulamanınkidir.
func (s *Store) TrafficHours(ctx context.Context, appID string, since int64) ([]TrafficHour, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT hour_unix, SUM(requests), SUM(errors), MAX(covered) FROM traffic_hours
		WHERE hour_unix >= ? AND (? = '' OR app_id = ?)
		GROUP BY hour_unix ORDER BY hour_unix`, since, appID, appID)
	if err != nil {
		return nil, fmt.Errorf("could not read traffic history: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []TrafficHour
	for rows.Next() {
		var h TrafficHour
		if err := rows.Scan(&h.Hour, &h.Requests, &h.Errors, &h.Covered); err != nil {
			return nil, fmt.Errorf("could not read traffic history: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("could not read traffic history: %w", err)
	}
	return out, nil
}

// AddHostSample, ölçümü yazar; aynı saniyenin ikinci ölçümü ilkinin yerine geçer.
func (s *Store) AddHostSample(ctx context.Context, h HostSample) error {
	if _, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO host_samples
			(at_unix, cpu_permille, memory_used, memory_total, disk_used, disk_total, rx_rate, tx_rate)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		h.At, h.CPUPermille, h.MemoryUsed, h.MemoryTotal, h.DiskUsed, h.DiskTotal, h.RxRate, h.TxRate); err != nil {
		return fmt.Errorf("could not write the host sample: %w", err)
	}
	return nil
}

// HostSamples, since'ten beri ölçümlerin step saniyelik ortalamaları, eskiden
// yeniye. Hiç ölçüm olmayan aralık dönmez; hiç ölçülmeyen alan nil kalır.
func (s *Store) HostSamples(ctx context.Context, since, step int64) ([]HostSample, error) {
	if step <= 0 {
		return nil, fmt.Errorf("invalid history step %d", step)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT at_unix / ?1 * ?1 AS bucket,
			CAST(AVG(cpu_permille) AS INTEGER), CAST(AVG(memory_used) AS INTEGER), CAST(AVG(memory_total) AS INTEGER),
			CAST(AVG(disk_used) AS INTEGER), CAST(AVG(disk_total) AS INTEGER),
			CAST(AVG(rx_rate) AS INTEGER), CAST(AVG(tx_rate) AS INTEGER)
		FROM host_samples WHERE at_unix >= ?2 GROUP BY bucket ORDER BY bucket`, step, since)
	if err != nil {
		return nil, fmt.Errorf("could not read host history: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []HostSample
	for rows.Next() {
		var h HostSample
		if err := rows.Scan(&h.At, &h.CPUPermille, &h.MemoryUsed, &h.MemoryTotal, &h.DiskUsed, &h.DiskTotal, &h.RxRate, &h.TxRate); err != nil {
			return nil, fmt.Errorf("could not read host history: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("could not read host history: %w", err)
	}
	return out, nil
}

// PruneHistory, before'dan eski geçmişi siler.
func (s *Store) PruneHistory(ctx context.Context, before time.Time) error {
	for _, query := range []string{
		`DELETE FROM traffic_hours WHERE hour_unix < ?`,
		`DELETE FROM host_samples WHERE at_unix < ?`,
	} {
		if _, err := s.db.ExecContext(ctx, query, before.Unix()); err != nil {
			return fmt.Errorf("could not prune history: %w", err)
		}
	}
	return nil
}

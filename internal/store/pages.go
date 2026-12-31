package store

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
)

// SitePages, ziyaretçinin uygulama yerine gördüğü sayfalar (K-220). Boş bakım
// metni Kadran'ın kendi metni, boş hata başlığı "sayfa yok" demektir.
type SitePages struct {
	Maintenance      bool   `json:"maintenance,omitempty"`
	MaintenanceTitle string `json:"maintenance_title,omitempty"`
	MaintenanceText  string `json:"maintenance_text,omitempty"`
	ErrorTitle       string `json:"error_title,omitempty"`
	ErrorText        string `json:"error_text,omitempty"`
}

// Value ve Scan, sütunu JSON olarak yazar ve okur.
func (p SitePages) Value() (driver.Value, error) {
	raw, err := json.Marshal(p)
	return string(raw), err
}

func (p *SitePages) Scan(v any) error {
	raw, ok := v.(string)
	if !ok || json.Unmarshal([]byte(raw), p) != nil {
		return errors.New("invalid site pages")
	}
	return nil
}

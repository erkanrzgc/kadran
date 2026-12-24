// Package appdb, bir uygulamanın kendi ağında çalışan veritabanının
// ayrılmış adlarını tanımlar (K-171).
package appdb

import "regexp"

// Veritabanı, uygulamanın kendi app_id'si altında çalışır; onu uygulamanın
// sürümlerinden ayıran tek şey sürüm adıdır. Deponun ürettiği sürüm adları
// "r" ile başlar (store.ReleaseID), yani çakışmaz.
const (
	// ReleaseID, veritabanı konteynerinin sürüm adıdır.
	ReleaseID = "db"
	// JobReleaseID, yedek ve geri yükleme gibi tek seferlik işlerin sürüm adıdır.
	JobReleaseID = "dbjob"
	// DumpVolume, yedeklerin durduğu diskin adıdır.
	DumpVolume = "pgdump"
)

// dataVolumePat, veri dizininin adıdır. Her kurulum yeni bir ad alır, böylece
// eski verinin üstüne kurulum olmaz.
var dataVolumePat = regexp.MustCompile(`^pgdata-[0-9a-f]{16}$`)

// ReservedRelease, adın bir uygulama sürümüne değil veritabanına ait olduğunu
// söyler.
func ReservedRelease(id string) bool {
	return id == ReleaseID || id == JobReleaseID
}

// ReservedVolume, adın veritabanının disklerine ayrıldığını söyler.
func ReservedVolume(name string) bool {
	return name == DumpVolume || dataVolumePat.MatchString(name)
}

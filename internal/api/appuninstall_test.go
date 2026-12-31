package api

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"

	"github.com/erkanrzgc/kadran/internal/dbsetup"
	kadranv1 "github.com/erkanrzgc/kadran/internal/pb/kadran/v1"
	"github.com/erkanrzgc/kadran/internal/store"
	"github.com/erkanrzgc/kadran/internal/totp"
)

// ── Tek seferde kaldırma (K-221) ──────────────────────────────────────

// kayitliServis, silinince kaydını da silen sahte; olanları sırayla yazar.
type kayitliServis struct {
	fakeDatabases
	name                 string
	records              *store.Databases
	log                  *[]string
	backupErr, deleteErr error
}

func (f *kayitliServis) Backup(context.Context, string) (store.DatabaseBackup, error) {
	*f.log = append(*f.log, "backup "+f.name)
	return testBackup, f.backupErr
}

func (f *kayitliServis) Delete(ctx context.Context, appID string, skip bool) (dbsetup.Deleted, error) {
	if f.deleteErr != nil {
		return dbsetup.Deleted{}, f.deleteErr
	}
	entry := "delete " + f.name
	if !skip {
		entry += " with a second backup"
	}
	*f.log = append(*f.log, entry)
	if err := f.records.BeginDatabaseDelete(ctx, appID); err != nil {
		return dbsetup.Deleted{}, err
	}
	_, err := f.records.FinishDatabaseDelete(ctx, appID)
	return dbsetup.Deleted{DataVolume: f.name + "-0123456789abcdef"}, err
}

// servisliKur, "blog"a hazır bir Postgres ve Redis ekler.
func servisliKur(t *testing.T) (d *totpDuzenek, exec *fakeExec, vekil *siraliVekil, pg, redis *kayitliServis, log *[]string) {
	t.Helper()
	d, exec, vekil = canliKur(t, kadranv1.SessionPolicy_SESSION_POLICY_EIGHT_HOURS)
	log = &[]string{}
	pg = &kayitliServis{name: "pgdata", records: d.db.Postgres(), log: log}
	redis = &kayitliServis{name: "redisdata", records: d.db.Redis(), log: log}
	for _, f := range []*kayitliServis{pg, redis} {
		if _, err := f.records.CreateDatabase(t.Context(), store.AppDatabase{
			AppID: "blog", SourceCommit: strings.Repeat("a", 40), DataVolume: f.name + "-0123456789abcdef",
		}); err != nil {
			t.Fatal(err)
		}
		if err := f.records.FinishDatabaseCreate(t.Context(), "blog"); err != nil {
			t.Fatal(err)
		}
	}
	d.srv.databases.Databases, d.srv.redis.Databases = pg, redis
	return d, exec, vekil, pg, redis, log
}

func (d *totpDuzenek) kaldir(ctx context.Context, skip bool) (*kadranv1.DeleteAppResponse, error) {
	return d.istemci(yonetici).DeleteApp(ctx, &kadranv1.DeleteAppRequest{AppId: "blog", Live: true, Services: true, SkipBackup: skip})
}

func TestUninstallAsksForTheCodeBeforeTouchingAnything(t *testing.T) {
	d, exec, vekil, _, _, log := servisliKur(t)
	_, err := d.kaldir(oturumla(d.jeton), false)
	durumMesaj(t, err, codes.Unauthenticated, msgNeedsFreshCode)
	_, err = d.kaldir(d.kodla(totp.CodeMetadataKey, "000000"), false)
	durumMesaj(t, err, codes.PermissionDenied, "")
	dokunulmadi(t, d, exec, vekil)
	if len(*log) != 0 {
		t.Fatalf("kodsuz iş: %v", *log)
	}

	resp, err := d.kaldir(d.kodla(totp.CodeMetadataKey, d.yeniKod()), false)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"backup pgdata", "backup redisdata", "delete pgdata", "delete redisdata"}; !reflect.DeepEqual(*log, want) {
		t.Errorf("sıra %v", *log)
	}
	if want := []string{"pgdata-0123456789abcdef", "redisdata-0123456789abcdef"}; !reflect.DeepEqual(resp.GetVolumesKept(), want) {
		t.Errorf("diskte kalan %v", resp.GetVolumesKept())
	}
	if _, err := d.db.GetApp(t.Context(), "blog"); !errors.Is(err, store.ErrAppNotFound) {
		t.Errorf("kayıt duruyor: %v", err)
	}
	if _, err := d.db.GetApp(t.Context(), "komsu"); err != nil {
		t.Errorf("komşu gitti: %v", err)
	}
}

// İkinci yedek alınamazsa birincisinin veritabanı da yerinde kalır.
func TestUninstallStopsWhenABackupFails(t *testing.T) {
	d, exec, vekil, _, redis, log := servisliKur(t)
	redis.backupErr = errors.New("disk dolu")
	_, err := d.kaldir(d.kodla(totp.CodeMetadataKey, d.yeniKod()), false)
	if err == nil || !strings.Contains(err.Error(), "nothing was removed") || !strings.Contains(err.Error(), "-skip-backup") {
		t.Fatalf("%v", err)
	}
	dokunulmadi(t, d, exec, vekil)
	if want := []string{"backup pgdata", "backup redisdata"}; !reflect.DeepEqual(*log, want) {
		t.Errorf("%v", *log)
	}
	*log = nil
	if _, err := d.kaldir(d.kodla(totp.CodeMetadataKey, d.yeniKod()), true); err != nil {
		t.Fatal(err)
	}
	if want := []string{"delete pgdata", "delete redisdata"}; !reflect.DeepEqual(*log, want) {
		t.Errorf("yedeksiz: %v", *log)
	}
}

func TestUninstallContinuesWhereItStopped(t *testing.T) {
	d, _, _, _, redis, log := servisliKur(t)
	redis.deleteErr = errors.New("docker yok")
	if _, err := d.kaldir(d.kodla(totp.CodeMetadataKey, d.yeniKod()), true); err == nil {
		t.Fatal("düşen kaldırma başarılı sayıldı")
	}
	if _, err := d.db.GetApp(t.Context(), "blog"); err != nil {
		t.Fatalf("kayıt Redis dururken silindi: %v", err)
	}
	redis.deleteErr = nil
	if _, err := d.kaldir(d.kodla(totp.CodeMetadataKey, d.yeniKod()), true); err != nil {
		t.Fatal(err)
	}
	if want := []string{"delete pgdata", "delete redisdata"}; !reflect.DeepEqual(*log, want) {
		t.Errorf("%v", *log)
	}
}

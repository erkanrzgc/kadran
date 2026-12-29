package cli

import (
	"testing"

	"github.com/erkanrzgc/kadran/internal/catalog"
)

// Parçalı tarif: sunucuya giden tanımda parça kendi Dockerfile'ı, diski ve
// uygulamayla AYNI parolayla durur.
func TestRecipeSpecCarriesTheParts(t *testing.T) {
	recipe := notesRecipe
	recipe.StartSeconds = 240
	recipe.Secrets = map[string]int{"DB_PASS": 24, "ADMIN_PASSWORD": 16}
	recipe.Parts = []catalog.Part{{
		Name: "mysql", Title: "MariaDB", Port: 3306, User: 999, Memory: 512,
		Env: map[string]string{"MARIADB_PASSWORD": "{{DB_PASS}}"}, Volumes: []catalog.Volume{{Name: "data", Path: "/var/lib/mysql"}},
	}}
	c, _, _ := dbCLI()
	fs, o := c.appInstallFlags()
	if err := fs.Parse([]string{"-domain", "notes.example.org"}); err != nil {
		t.Fatal(err)
	}
	spec, err := c.recipeSpec(recipe, o)
	if err != nil {
		t.Fatal(err)
	}
	if spec.GetStartSeconds() != 240 || !spec.GetStopFirst() {
		t.Errorf("açılış ayarları gitmedi: %d %t", spec.GetStartSeconds(), spec.GetStopFirst())
	}
	p := spec.GetParts().GetItems()
	if len(p) != 1 {
		t.Fatalf("%d parça", len(p))
	}
	if p[0].GetDockerfilePath() != "notes/part-mysql.Dockerfile" || p[0].GetPort() != 3306 || p[0].GetLimits().GetMemoryBytes() != 512<<20 ||
		p[0].GetVolumes()[0].GetMountPath() != "/var/lib/mysql" {
		t.Errorf("%v", p[0])
	}
	if pass := spec.GetEnv()["DB_PASS"]; len(pass) != 48 || p[0].GetEnv()["MARIADB_PASSWORD"] != pass {
		t.Error("parça uygulamayla aynı parolayı almadı")
	}
	if got := totalMemory(spec); got != 768<<20 {
		t.Errorf("sığma denetimi parçayı saymıyor: %d", got)
	}
}

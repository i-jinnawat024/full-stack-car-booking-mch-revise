package migrate

import (
	"strings"
	"testing"
	"testing/fstest"

	"carbooking/db"
)

func files(m map[string]string) fstest.MapFS {
	f := fstest.MapFS{}
	for name, body := range m {
		f["migrations/"+name] = &fstest.MapFile{Data: []byte(body)}
	}
	return f
}

func TestLoadOrdersAndChecksums(t *testing.T) {
	ms, err := Load(files(map[string]string{
		"0002_add_x.sql": "ALTER TABLE a ADD x int;",
		"0001_init.sql":  "CREATE TABLE a ();",
		"0003_b2b.sql":   "SELECT 1;",
	}), "migrations")
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 3 || ms[0].Name != "init" || ms[1].Name != "add_x" || ms[2].Name != "b2b" || ms[0].Version != 1 || ms[2].Version != 3 {
		t.Fatalf("%+v", ms)
	}
	if len(ms[0].Checksum) != 64 || ms[0].Checksum == ms[1].Checksum {
		t.Errorf("checksums: %q %q", ms[0].Checksum, ms[1].Checksum)
	}
	again, _ := Load(files(map[string]string{"0001_init.sql": "CREATE TABLE a ();"}), "migrations")
	if again[0].Checksum != ms[0].Checksum {
		t.Error("the checksum must depend on the content only")
	}
	other, _ := Load(files(map[string]string{"0001_init.sql": "CREATE TABLE a ( );"}), "migrations")
	if other[0].Checksum == ms[0].Checksum {
		t.Error("a one-character change must change the checksum")
	}
}

func TestLoadRejectsMistakes(t *testing.T) {
	for name, tc := range map[string]struct {
		in   map[string]string
		want string
	}{
		"gap":               {map[string]string{"0001_a.sql": "x", "0003_c.sql": "x"}, "expected version 0002"},
		"starts at two":     {map[string]string{"0002_a.sql": "x"}, "expected version 0001"},
		"starts at zero":    {map[string]string{"0000_a.sql": "x", "0001_b.sql": "x"}, "expected version 0001"},
		"duplicate":         {map[string]string{"0001_a.sql": "x", "0001_b.sql": "x"}, "appears twice"},
		"no number":         {map[string]string{"init.sql": "x"}, "not named"},
		"3 digits":          {map[string]string{"001_init.sql": "x"}, "not named"},
		"upper case":        {map[string]string{"0001_Init.sql": "x"}, "not named"},
		"spaces":            {map[string]string{"0001_my init.sql": "x"}, "not named"},
		"double underscore": {map[string]string{"0001_a__b.sql": "x"}, "not named"},
		"trailing under":    {map[string]string{"0001_a_.sql": "x"}, "not named"},
		"wrong extension":   {map[string]string{"0001_a.sql.bak": "x"}, "not named"},
		"empty file":        {map[string]string{"0001_a.sql": " \n\t "}, "is empty"},
	} {
		_, err := Load(files(tc.in), "migrations")
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want it to mention %q", name, err, tc.want)
		}
	}
	if _, err := Load(files(map[string]string{}), "elsewhere"); err == nil {
		t.Error("a missing directory is an error")
	}
	f := files(map[string]string{"0001_a.sql": "x"})
	f["migrations/sub/0002_b.sql"] = &fstest.MapFile{Data: []byte("x")}
	if _, err := Load(f, "migrations"); err == nil || !strings.Contains(err.Error(), "directory") {
		t.Errorf("a sub-directory: %v", err)
	}
}

// The files that ship are valid: this is what stops a bad file name reaching the image.
func TestEmbeddedMigrationsLoad(t *testing.T) {
	ms, err := Load(db.Migrations, "migrations")
	if err != nil || len(ms) == 0 {
		t.Fatalf("%v (%d files)", err, len(ms))
	}
	if ms[0].Name != "init" {
		t.Errorf("first migration is %q", ms[0].Name)
	}
}

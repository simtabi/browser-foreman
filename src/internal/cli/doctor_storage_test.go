package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simtabi/browser-foreman/src/internal/config"
)

// doctor looks; it does not make. A storage folder that is not there yet is reported, and left not there.
func TestDoctorDoesNotMakeTheStorageFolder(t *testing.T) {
	var c config.Config
	c.Storage.Driver, c.Storage.Path = "json", filepath.Join(t.TempDir(), "not-yet")
	var out bytes.Buffer
	k := &checkup{out: &out}
	doctorStorage(k, c)
	if _, err := os.Stat(c.Storage.Path); !os.IsNotExist(err) {
		t.Fatalf("doctor made %s", c.Storage.Path)
	}
	if k.failed || !strings.Contains(out.String(), "made at the first start") {
		t.Fatalf("%s", out.String())
	}
}

// With the postgres driver the folder is not where the data is: doctor checks the database answers.
func TestDoctorChecksAPostgresStoreByConnecting(t *testing.T) {
	var c config.Config
	c.Storage.Driver, c.Storage.DSN = "postgres", "postgres://nobody@127.0.0.1:9/none?sslmode=disable&connect_timeout=2"
	var out bytes.Buffer
	k := &checkup{out: &out}
	doctorStorage(k, c)
	if !k.failed || !strings.Contains(out.String(), "fail  storage: the postgres database") {
		t.Fatalf("%s", out.String())
	}
}

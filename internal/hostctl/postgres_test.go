package hostctl

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestManagedPostgresComposePreservesBotAndIsIdempotent(t *testing.T) {
	const sample = `name: remnachillbot
# Keep these settings, including the SQLite selection.
services:
  bot:
    image: example/bot:v1
    environment:
      - DB_KIND=sqlite
      - DATABASE_URL=postgres://example/keep
      - TEST_FLAG
  proxy:
    image: example/proxy:1
volumes:
  bot-data:
    external: true
`
	output, changed, err := managedPostgresCompose([]byte(sample))
	if err != nil || !changed {
		t.Fatalf("provision changed=%v, err=%v", changed, err)
	}
	var initial, result map[string]any
	if err := yaml.Unmarshal([]byte(sample), &initial); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(output, &result); err != nil {
		t.Fatal(err)
	}
	services := result["services"].(map[string]any)
	if !reflect.DeepEqual(services["db"], managedPostgresService()) {
		t.Fatalf("managed db service: %+v", services["db"])
	}
	delete(services, "db")
	volumes := result["volumes"].(map[string]any)
	if value, found := volumes[postgresVolume]; !found || value != nil {
		t.Fatalf("managed volume: %+v", volumes)
	}
	delete(volumes, postgresVolume)
	if !reflect.DeepEqual(initial, result) || !bytes.Contains(output, []byte("# Keep these settings, including the SQLite selection.")) {
		t.Fatalf("existing Compose settings changed:\n%s", output)
	}
	second, changed, err := managedPostgresCompose(output)
	if err != nil || changed || !bytes.Equal(second, output) {
		t.Fatalf("repeat changed=%v, err=%v\n%s", changed, err, second)
	}
}

func TestManagedPostgresComposeRefusesConflicts(t *testing.T) {
	const services = "services:\n  bot:\n    image: example/bot:v1\n"
	managed, _, err := managedPostgresCompose([]byte(services))
	if err != nil {
		t.Fatal(err)
	}
	const volumeLine = "  pg-data: null"
	if !bytes.Contains(managed, []byte(volumeLine)) {
		t.Fatalf("new managed volume expected:\n%s", managed)
	}
	for title, input := range map[string][]byte{
		"custom db":                       []byte(services + "  db:\n    image: postgres:17-alpine\n"),
		"occupied volume":                 []byte(services + "volumes:\n  pg-data:\n    external: true\n"),
		"ordinary occupied volume":        []byte(services + "volumes:\n  pg-data: {}\n"),
		"managed db with external volume": bytes.ReplaceAll(managed, []byte(volumeLine), []byte("  pg-data:\n    external: true")),
		"include":                         []byte("include: [external.yml]\n" + services),
		"second document":                 []byte(services + "---\nservices: {}\n"),
	} {
		t.Run(title, func(t *testing.T) {
			output, changed, err := managedPostgresCompose(input)
			if err == nil || changed || output != nil {
				t.Fatalf("unsafe provisioning changed=%v, err=%v\n%s", changed, err, output)
			}
		})
	}
}

func TestManagedPostgresComposeReusesWizardDatabase(t *testing.T) {
	const sample = "services:\n  bot:\n    image: example/bot:v1\n"
	file := filepath.Join(t.TempDir(), "compose.yml")
	if err := os.WriteFile(file, []byte(sample), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Controller{composeFile: file}
	if err := c.addPostgresToCompose(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	output, changed, err := managedPostgresCompose(data)
	if err != nil || changed || !bytes.Equal(output, data) {
		t.Fatalf("could not reuse the wizard's managed setup: changed=%v, err=%v", changed, err)
	}
}

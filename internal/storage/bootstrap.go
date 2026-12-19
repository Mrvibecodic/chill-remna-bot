package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type Bootstrap struct {
	DBKind string `json:"db_kind"`
	DSN    string `json:"dsn"`
}

func bootstrapPath(dataDir string) string {
	return filepath.Join(dataDir, "bootstrap.json")
}

func LoadBootstrap(dataDir string) (*Bootstrap, error) {
	data, err := os.ReadFile(bootstrapPath(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var b Bootstrap
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

func SaveBootstrap(dataDir string, b *Bootstrap) error {
	commit, discard, err := PrepareBootstrap(dataDir, b)
	if err != nil {
		return err
	}
	defer discard()
	return commit()
}

// PrepareBootstrap stages a durable replacement before a caller changes databases.
// Call discard on every exit. Only commit makes the staged settings visible.
func PrepareBootstrap(dataDir string, b *Bootstrap) (commit func() error, discard func(), err error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, nil, err
	}
	path := bootstrapPath(dataDir)
	if file, err := os.Lstat(path); err == nil && file.IsDir() {
		return nil, nil, errors.New("bootstrap path is a directory")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	temp, err := os.CreateTemp(dataDir, ".bootstrap-*.json")
	if err != nil {
		return nil, nil, err
	}
	name := temp.Name()
	remove := func() { _ = os.Remove(name) }
	_, writeErr := temp.Write(data)
	if writeErr == nil {
		writeErr = temp.Sync()
	}
	if err := errors.Join(writeErr, temp.Close()); err != nil {
		remove()
		return nil, nil, err
	}
	return func() error { return os.Rename(name, path) }, remove, nil
}

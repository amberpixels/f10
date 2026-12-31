package remote

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/amberpixels/f10/cli/internal/flock"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// DefaultPort is the listener's port when the setting names none.
const DefaultPort = 7410

// A Config is the listener setting: off unless enabled.
type Config struct {
	Enabled bool `json:"enabled"`
	Port    int  `json:"port,omitempty"`
	// MCP serves the API as MCP tools at MCPPath on the listener.
	MCP bool `json:"mcp,omitempty"`
	// LocalPort is the port of the loopback listener f10 web opens,
	// which runs whether Enabled is set or not. 0 means DefaultLocalPort.
	LocalPort int `json:"local_port,omitempty"`
}

// ListenPort is the port the listener binds.
func (c Config) ListenPort() int {
	if c.Port > 0 {
		return c.Port
	}

	return DefaultPort
}

// Dir holds the setting and the tokens. It lives in the user's f10 dir, not
// the run dir, because the run dir may be a tmpfs a reboot empties.
func Dir() (string, error) {
	dir, err := storage.UserFilesDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(dir, "remote"), nil
}

func configPath(dir string) string { return filepath.Join(dir, "config.json") }

// ReadConfig is the setting in dir; a missing file reads as off.
func ReadConfig(dir string) (Config, error) {
	raw, err := os.ReadFile(configPath(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, nil
	}

	if err != nil {
		return Config{}, err
	}

	var c Config
	if err := json.Unmarshal(raw, &c); err != nil {
		return Config{}, fmt.Errorf("%s does not read as the remote setting: %w", configPath(dir), err)
	}

	return c, nil
}

// writeWait is how long a write waits for another one.
const writeWait = 5 * time.Second

// lock makes the directory first, for this user alone, because the tokens
// are in it too.
func lock(dir string) (func(), error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}

	return flock.Wait(filepath.Join(dir, "config.lock"), writeWait)
}

// Update changes the setting in dir. Two changes at once both last.
func Update(dir string, change func(*Config)) (Config, error) {
	release, err := lock(dir)
	if err != nil {
		return Config{}, err
	}
	defer release()

	c, err := ReadConfig(dir)
	if err != nil {
		return c, err
	}

	change(&c)

	return c, WriteConfig(dir, c)
}

// Edit changes the keys of the setting in dir under its lock. change gets the
// file as it is, nil for none, and its keys, which it changes in place. The
// answer is the text written, nil where change answers false or fails.
func Edit(dir string, change func(raw []byte, keys map[string]json.RawMessage) (bool, error)) ([]byte, error) {
	release, err := lock(dir)
	if err != nil {
		return nil, err
	}
	defer release()

	raw, err := os.ReadFile(configPath(dir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	keys, err := keysOf(dir, raw)
	if err != nil {
		return nil, err
	}

	if ok, err := change(raw, keys); err != nil || !ok {
		return nil, err
	}

	text, err := json.MarshalIndent(keys, "", "  ")
	if err != nil {
		return nil, err
	}

	text = append(text, '\n')

	return text, writeFile(configPath(dir), text)
}

// ReadKeys is what the file in dir holds, key by key, so an off that
// somebody wrote is told from one nobody did.
func ReadKeys(dir string) (map[string]json.RawMessage, error) {
	raw, err := os.ReadFile(configPath(dir))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	return keysOf(dir, raw)
}

// keysOf is the keys of raw, none for a file that is not there.
func keysOf(dir string, raw []byte) (map[string]json.RawMessage, error) {
	keys := map[string]json.RawMessage{}
	if raw == nil {
		return keys, nil
	}

	if err := json.Unmarshal(raw, &keys); err != nil {
		return nil, fmt.Errorf("%s does not read as the remote setting: %w", configPath(dir), err)
	}

	// a file that holds null
	if keys == nil {
		keys = map[string]json.RawMessage{}
	}

	return keys, nil
}

// WriteConfig replaces the setting in dir.
func WriteConfig(dir string, c Config) error {
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}

	return writeFile(configPath(dir), append(raw, '\n'))
}

// writeFile replaces path through a rename, so a reader never sees half a
// file, and keeps it to this user.
func writeFile(path string, raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()

		return err
	}

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()

		return err
	}

	if err := tmp.Close(); err != nil {
		return err
	}

	return os.Rename(tmp.Name(), path)
}

package blob

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Dir stores objects as files in a local directory, for running locally.
// An object's generation is its file's modification time in milliseconds,
// which each write sets to a later one than any before it, so conditional
// writes work within one process.
type Dir struct {
	root string
	// Held while writing, so a conditional write's check and write are
	// atomic, with the last generation written.
	mu   sync.Mutex
	last int64
}

var _ Versioned = (*Dir)(nil)

// NewDir creates a store in the directory, creating it if needed.
func NewDir(root string) (*Dir, error) {
	root = filepath.Clean(root)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("failed to create %s: %w", root, err)
	}
	return &Dir{root: root}, nil
}

func (d *Dir) path(key string) (string, error) {
	if err := ValidateKey(key); err != nil {
		return "", err
	}
	return filepath.Join(d.root, filepath.FromSlash(key)), nil
}

func (d *Dir) Put(_ context.Context, key string, data []byte, _ string) error {
	path, err := d.path(key)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.write(path, data)
}

func (d *Dir) PutIfGeneration(_ context.Context, key string, data []byte, _ string, generation int64) error {
	path, err := d.path(key)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	current, err := fileGeneration(path)
	if err != nil {
		return err
	}
	if current != generation {
		return ErrConflict
	}
	return d.write(path, data)
}

// fileGeneration returns the generation of the file at path, 0 if there's
// none.
func fileGeneration(path string) (int64, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("failed to read file: %w", err)
	}
	return info.ModTime().UnixMilli(), nil
}

// write writes an object's file, with d.mu held.
func (d *Dir) write(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}
	// Write to a temporary file first, so readers never see a partial file.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return fmt.Errorf("failed to create file: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("failed to write file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}
	d.last = max(time.Now().UnixMilli(), d.last+1)
	if err := os.Chtimes(tmp.Name(), time.Time{}, time.UnixMilli(d.last)); err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}
	return nil
}

func (d *Dir) Get(ctx context.Context, key string) ([]byte, error) {
	data, _, err := d.GetGeneration(ctx, key)
	return data, err
}

func (d *Dir) GetGeneration(_ context.Context, key string) ([]byte, int64, error) {
	path, err := d.path(key)
	if err != nil {
		return nil, 0, err
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, 0, ErrNotFound
		}
		return nil, 0, fmt.Errorf("failed to read file: %w", err)
	}
	defer f.Close()
	// The open file is the one read, even if a write replaces it meanwhile.
	info, err := f.Stat()
	if err != nil {
		return nil, 0, fmt.Errorf("failed to read file: %w", err)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to read file: %w", err)
	}
	return data, info.ModTime().UnixMilli(), nil
}

func (d *Dir) Delete(_ context.Context, key string) error {
	path, err := d.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("failed to delete file: %w", err)
	}
	// Remove the directories left empty, up to the root. Removing a
	// directory that isn't empty fails, which ends the cleanup.
	for dir := filepath.Dir(path); dir != d.root && len(dir) > len(d.root); dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil {
			break
		}
	}
	return nil
}

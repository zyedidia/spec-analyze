package main

import (
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"
)

// DB is a directory-based result store.
type DB struct {
	Path string
}

// Source records an .rsf file ingested into the DB.
type Source struct {
	Path       string    `json:"path"`
	Sha256     string    `json:"sha256"`
	ImportedAt time.Time `json:"imported_at"`
	RunNumber  int       `json:"run_number"`
	Suite      string    `json:"suite"`
	Size       string    `json:"size"`
	ID         string    `json:"id"`
}

// Binary describes a benchmark executable that was inspected at import time.
// We always record its sizes and content hash; if --copy-binaries was set
// during import, Path holds the in-DB relative path to the copied file.
type Binary struct {
	Size       int64     `json:"size"`      // total file size
	CodeSize   int64     `json:"code_size"` // sum of ALLOC|EXECINSTR ELF sections
	Sha256     string    `json:"sha256"`
	SrcPath    string    `json:"src_path"`
	Path       string    `json:"path,omitempty"` // set only when copied into the DB
	RecordedAt time.Time `json:"recorded_at"`
}

// LabelData is everything we know about one label.
type LabelData struct {
	Label      string            `json:"label"`
	Sources    []Source          `json:"sources"`
	Iterations []Iteration       `json:"iterations"`
	Binaries   map[string]Binary `json:"binaries"`
}

func openDB(path string) (*DB, error) {
	if err := os.MkdirAll(path, 0755); err != nil {
		return nil, err
	}
	return &DB{Path: path}, nil
}

func (db *DB) labelDir(label string) string {
	return filepath.Join(db.Path, label)
}

func (db *DB) loadLabel(label string) (*LabelData, error) {
	p := filepath.Join(db.labelDir(label), "data.json")
	f, err := os.Open(p)
	if err != nil {
		if os.IsNotExist(err) {
			return &LabelData{Label: label, Binaries: map[string]Binary{}}, nil
		}
		return nil, err
	}
	defer f.Close()

	var ld LabelData
	if err := json.NewDecoder(f).Decode(&ld); err != nil {
		return nil, err
	}
	if ld.Binaries == nil {
		ld.Binaries = map[string]Binary{}
	}
	return &ld, nil
}

func (db *DB) saveLabel(ld *LabelData) error {
	dir := db.labelDir(ld.Label)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	p := filepath.Join(dir, "data.json")
	tmp := p + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(ld); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, p)
}

func (db *DB) labels() ([]string, error) {
	ents, err := os.ReadDir(db.Path)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(db.Path, e.Name(), "data.json")); err == nil {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

func sha256File(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// inspectBinary measures srcPath without copying: total file size, sha256,
// and the sum of ALLOC|EXECINSTR section sizes from the ELF header.
func inspectBinary(srcPath string) (Binary, error) {
	sum, size, err := sha256File(srcPath)
	if err != nil {
		return Binary{}, err
	}
	codeSize, err := elfCodeSize(srcPath)
	if err != nil {
		return Binary{}, err
	}
	return Binary{
		Size:       size,
		CodeSize:   codeSize,
		Sha256:     sum,
		SrcPath:    srcPath,
		RecordedAt: time.Now(),
	}, nil
}

// copyBinary inspects srcPath and copies it into <db>/<label>/binaries/<benchmark>.
// The returned Binary has Path set to the in-DB relative location.
func (db *DB) copyBinary(label, benchmark, srcPath string) (Binary, error) {
	b, err := inspectBinary(srcPath)
	if err != nil {
		return Binary{}, err
	}
	dir := filepath.Join(db.labelDir(label), "binaries")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return Binary{}, err
	}
	info, err := os.Stat(srcPath)
	if err != nil {
		return Binary{}, err
	}
	src, err := os.Open(srcPath)
	if err != nil {
		return Binary{}, err
	}
	defer src.Close()

	dst := filepath.Join(dir, benchmark)
	tmp := dst + ".tmp"
	df, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return Binary{}, err
	}
	if _, err := io.Copy(df, src); err != nil {
		df.Close()
		os.Remove(tmp)
		return Binary{}, err
	}
	if err := df.Close(); err != nil {
		os.Remove(tmp)
		return Binary{}, err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return Binary{}, err
	}
	b.Path = filepath.Join("binaries", benchmark)
	return b, nil
}

// elfCodeSize sums the sizes of all ALLOC + EXECINSTR sections — i.e. the
// loaded executable code in the binary, excluding rodata, debug info, etc.
func elfCodeSize(path string) (int64, error) {
	f, err := elf.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var total int64
	for _, s := range f.Sections {
		if s.Flags&elf.SHF_ALLOC != 0 && s.Flags&elf.SHF_EXECINSTR != 0 {
			total += int64(s.Size)
		}
	}
	return total, nil
}

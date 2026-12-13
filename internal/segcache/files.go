package segcache

import (
	"context"
	"io"
	"io/fs"
	"os"
)

type cacheFile interface {
	io.Reader
	io.Writer
	io.Closer
	Stat() (fs.FileInfo, error)
	Sync() error
}

type fileStore interface {
	OpenFile(context.Context, string, int, fs.FileMode) (cacheFile, error)
	ReadFile(context.Context, string) ([]byte, error)
	Stat(context.Context, string) (fs.FileInfo, error)
	ReadDir(context.Context, string) ([]fs.DirEntry, error)
	MkdirAll(context.Context, string, fs.FileMode) error
	Remove(context.Context, string) error
}

type localFiles struct{}

func (localFiles) OpenFile(_ context.Context, name string, flags int, mode fs.FileMode) (cacheFile, error) {
	return os.OpenFile(name, flags, mode)
}
func (localFiles) ReadFile(_ context.Context, name string) ([]byte, error)  { return os.ReadFile(name) }
func (localFiles) Stat(_ context.Context, name string) (fs.FileInfo, error) { return os.Stat(name) }
func (localFiles) ReadDir(_ context.Context, name string) ([]fs.DirEntry, error) {
	return os.ReadDir(name)
}
func (localFiles) MkdirAll(_ context.Context, name string, mode fs.FileMode) error {
	return os.MkdirAll(name, mode)
}
func (localFiles) Remove(_ context.Context, name string) error { return os.Remove(name) }

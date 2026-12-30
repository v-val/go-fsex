package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/sabhiram/go-gitignore"
)

// FileFilter is an interface for file matching
type FileFilter interface {
	// LoadFile loads patterns from file
	LoadFile(ignoreFile string) error
	// Match tests pathname
	Match(pathname string) bool
}

// fileFilterImpl implements FileFilter interface
type fileFilterImpl struct {
	matchers []*ignore.GitIgnore
	contents []string
}

// Match tests pathname
func (filter *fileFilterImpl) Match(pathname string) bool {
	for _, m := range filter.matchers {
		if m.MatchesPath(pathname) {
			return true
		}
	}
	return false
}

// LoadFile loads patterns from file
func (filter *fileFilterImpl) LoadFile(f string) error {
	i, err := ignore.CompileIgnoreFile(f)
	if err == nil {
		filter.matchers = append(filter.matchers, i)
	}
	return err
}

// NewFileFilter returns FileFilter built from patterns passed in arguments
func NewFileFilter(patterns ...string) FileFilter {
	return compileFilter(patterns, nil)
}

func compileFilter(patterns, contents []string) *fileFilterImpl {
	var m []*ignore.GitIgnore
	if len(patterns) > 0 {
		m = append(m, ignore.CompileIgnoreLines(patterns...))
	}
	for _, content := range contents {
		// Keep negated patterns scoped to their source file.
		m = append(m, ignore.CompileIgnoreLines(strings.Split(content, "\n")...))
	}
	return &fileFilterImpl{matchers: m, contents: contents}
}

// The targets and command-line patterns stay fixed until a configuration reload.
func loadIgnoreFilter(targets, patterns, files []string, current *fileFilterImpl) (*fileFilterImpl, error) {
	var contents []string
	read := func(path string) error {
		data, err := os.ReadFile(path)
		if err == nil {
			contents = append(contents, string(data))
		}
		return err
	}
	for _, f := range files {
		if err := read(f); err != nil {
			return nil, err
		}
	}
	for _, target := range targets {
		isDir, err := IsDir(target)
		if err != nil {
			return nil, err
		}
		if isDir {
			for _, name := range []string{".zzup.ignore", ".rsync.ignore"} {
				if err := read(filepath.Join(target, name)); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
			}
		}
	}
	// Avoid recompiling patterns and walking the directory tree on every run.
	if current != nil && reflect.DeepEqual(current.contents, contents) {
		return current, nil
	}

	filter := compileFilter(patterns, contents)
	for _, target := range targets {
		if filter.Match(target) {
			return nil, fmt.Errorf(`"%s" is to both watch and ignore`, target)
		}
	}
	return filter, nil
}

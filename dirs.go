package main

import (
	"os"
	"path/filepath"

	"github.com/fsnotify/fsnotify"
)

func IsDir(path string) (bool, error) {
	var r bool
	i, err := os.Stat(path)
	if err == nil {
		r = i.IsDir()
	}
	return r, err
}

func (app *fsex) GetSubDirs(path string, filter FileFilter) ([]string, error) {
	var r []string
	isDir, err := IsDir(path)
	if err == nil && isDir {
		var t = []string{path}
		var entries []os.DirEntry
		entries, err = os.ReadDir(path)
		if err == nil {
			for _, d := range entries {
				if d.IsDir() {
					p := filepath.Join(path, d.Name())
					if filter == nil || !filter.Match(p) {
						var subdirs []string
						subdirs, err = app.GetSubDirs(p, filter)
						if err != nil {
							Print("Error: %s", err)
							break
						}
						t = append(t, subdirs...)
					} else {
						Debug(`ignore "%s"`, p)
					}
				}
			}
			if err == nil {
				r = t
			}
		}
	}
	return r, err
}

// Keep the same watcher so queued events survive a change to the ignore rules.
func (app *fsex) syncWatches(watcher *fsnotify.Watcher, targets []string, filter FileFilter, recursive bool) error {
	next := make(map[string]bool)
	for _, target := range targets {
		next[filepath.Clean(target)] = true
		if recursive {
			dirs, err := app.GetSubDirs(target, filter)
			if err != nil {
				return err
			}
			for _, dir := range dirs {
				next[filepath.Clean(dir)] = true
			}
		}
	}

	// Add new watches before removing any of the old ones.
	var added []string
	for path := range next {
		if app.watchedPaths[path] {
			continue
		}
		if err := watcher.Add(path); err != nil {
			for _, path := range added {
				watcher.Remove(path)
			}
			return err
		}
		added = append(added, path)
	}
	for path := range app.watchedPaths {
		if !next[path] {
			// The OS may already have removed a watch for a deleted path.
			if err := watcher.Remove(path); err != nil {
				Debug(`Cannot remove watch for "%s": %v`, path, err)
			}
		}
	}
	app.watchedPaths = next
	return nil
}

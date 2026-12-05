package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

func ignoredDevPath(path string) bool {
	for _, part := range strings.Split(filepath.Clean(path), string(filepath.Separator)) {
		switch part {
		case ".git", ".geblang", ".geblang-cache", ".gebweb-cache", "build", "node_modules", "vendor":
			return true
		}
	}
	return false
}

// devOutputDirs are written by the dev loop itself, so changes there must not restart it.
type devOutputDirs []string

func newDevOutputDirs(dirs ...string) devOutputDirs {
	var out devOutputDirs
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		if abs, err := filepath.Abs(dir); err == nil {
			out = append(out, filepath.Clean(abs))
		}
	}
	return out
}

func (d devOutputDirs) contains(path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	for _, dir := range d {
		if abs == dir || strings.HasPrefix(abs, dir+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func addDevTree(watcher *fsnotify.Watcher, root string, outputs devOutputDirs) error {
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if ignoredDevPath(path) || outputs.contains(path) {
				return filepath.SkipDir
			}
			return watcher.Add(path)
		}
		return nil
	})
}

func relevantDevFile(path string) bool {
	if ignoredDevPath(path) {
		return false
	}
	name := filepath.Base(path)
	if name == ".env" || strings.HasPrefix(name, ".env.") || name == "geblang.lock" {
		return true
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".gb", ".yaml", ".yml", ".toml", ".json", ".html", ".twig", ".css", ".scss", ".sass", ".js", ".jsx", ".mjs", ".ts", ".tsx", ".svg", ".png", ".jpg", ".jpeg", ".gif", ".webp", ".woff", ".woff2":
		return true
	}
	return false
}

func watchDevProject(root string, outputDirs ...string) (*fsnotify.Watcher, <-chan struct{}, error) {
	outputs := newDevOutputDirs(outputDirs...)
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, nil, err
	}
	if err := addDevTree(watcher, root, outputs); err != nil {
		_ = watcher.Close()
		return nil, nil, err
	}
	changes := make(chan struct{}, 1)
	go func() {
		defer close(changes)
		timer := time.NewTimer(time.Hour)
		if !timer.Stop() {
			<-timer.C
		}
		defer timer.Stop()
		var tick <-chan time.Time
		for {
			select {
			case event, ok := <-watcher.Events:
				if !ok {
					return
				}
				if outputs.contains(event.Name) {
					continue
				}
				changed := relevantDevFile(event.Name)
				if event.Has(fsnotify.Create) {
					if info, err := os.Stat(event.Name); err == nil && info.IsDir() && !ignoredDevPath(event.Name) {
						if err := addDevTree(watcher, event.Name, outputs); err != nil {
							fmt.Fprintf(os.Stderr, "gebweb dev: watch new directory: %v\n", err)
						}
						changed = true
					}
				}
				if changed {
					timer.Reset(200 * time.Millisecond)
					tick = timer.C
				}
			case err, ok := <-watcher.Errors:
				if !ok {
					return
				}
				fmt.Fprintf(os.Stderr, "gebweb dev: watcher error: %v\n", err)
			case <-tick:
				select {
				case changes <- struct{}{}:
				default:
				}
				tick = nil
			}
		}
	}()
	return watcher, changes, nil
}

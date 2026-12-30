package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func Test_0008_ReloadIgnoreFiles(t *testing.T) {
	dir := t.TempDir()
	targets := []string{dir}
	files := []string{filepath.Join(dir, "rules")}
	patterns := []string{"*.fixed"}
	zzup := filepath.Join(dir, ".zzup.ignore")
	rsync := filepath.Join(dir, ".rsync.ignore")

	require.NoError(t, os.WriteFile(files[0], []byte("*.old\n"), 0600))
	require.NoError(t, os.WriteFile(zzup, []byte("*.zzup\n"), 0600))
	before, err := loadIgnoreFilter(targets, patterns, files, nil)
	require.NoError(t, err)
	require.True(t, before.Match("test.old"))
	require.True(t, before.Match("test.zzup"))

	require.NoError(t, os.WriteFile(files[0], []byte("*.new\n"), 0600))
	require.NoError(t, os.Remove(zzup))
	require.NoError(t, os.WriteFile(rsync, []byte("*.rsync\n"), 0600))
	after, err := loadIgnoreFilter(targets, patterns, files, before)
	require.NoError(t, err)
	require.False(t, after.Match("test.old"))
	require.False(t, after.Match("test.zzup"))
	require.True(t, after.Match("test.new"))
	require.True(t, after.Match("test.rsync"))
	require.True(t, after.Match("test.fixed"))

	unchanged, err := loadIgnoreFilter(targets, patterns, files, after)
	require.NoError(t, err)
	require.Same(t, after, unchanged)

	require.NoError(t, os.Remove(files[0]))
	_, err = loadIgnoreFilter(targets, patterns, files, after)
	require.True(t, os.IsNotExist(err))
	require.True(t, after.Match("test.new"))
}

func Test_0008_ReloadAfterCommand(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "watch")
	hidden := filepath.Join(target, "hidden", "nested")
	visible := filepath.Join(target, "visible", "nested")
	require.NoError(t, os.MkdirAll(hidden, 0700))
	require.NoError(t, os.MkdirAll(visible, 0700))
	rules := filepath.Join(dir, "rules")
	out := filepath.Join(dir, "runs")
	require.NoError(t, os.WriteFile(rules, []byte("hidden\n"), 0600))

	testRunApp(t, "-f", target, "-X", rules, "sh", "-c",
		`echo visible > "$1" && echo run >> "$2"`, "sh", rules, out)
	runs := func() int {
		data, _ := os.ReadFile(out)
		return bytes.Count(data, []byte("run\n"))
	}
	testNewFile(t, filepath.Join(target, "trigger"))
	require.Eventually(t, func() bool { return runs() == 1 }, 3*time.Second, 10*time.Millisecond)

	// The command has swapped which existing subtree is ignored.
	testNewFile(t, filepath.Join(visible, "ignored"))
	require.Never(t, func() bool { return runs() > 1 }, time.Second, 10*time.Millisecond)
	testNewFile(t, filepath.Join(hidden, "included"))
	require.Eventually(t, func() bool { return runs() == 2 }, 3*time.Second, 10*time.Millisecond)
}

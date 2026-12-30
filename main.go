// https://github.com/fsnotify/fsnotify
package main

import (
	"bytes"
	"flag"
	"fmt"
	"github.com/fsnotify/fsnotify"
	"github.com/v-val/go-fsex/build-vars"
	"os"
	"strconv"
	"strings"
	"time"
)

const AppId = "FsEx"

const FirstPublicationYear = "2022"

// Init - get config parameters from env
func init() {
	const EnvVerbosity = "FSEX_VERBOSITY"
	if s, ok := os.LookupEnv(EnvVerbosity); ok {
		q, err := strconv.Atoi(s)
		if err != nil {
			panic(fmt.Errorf(`environment %s: signed int expected, got "%s"`, EnvVerbosity, s))
		}
		SetQuietness(incrementableInt(q))
	}
}

// Main
func main() {
	run(os.Args[1:], nil)
}

func run(args []string, stop <-chan struct{}) {
	// Flag instructing to exit after detecting first changes
	runOnce := false
	// Flag instructing to clear the screen before executing command
	needClearScreenOnChanges := false
	// Disable watching subdirectories
	flagEnabledRecursiveWatch := true
	// Print version and exit
	flagPrintVersionAndExit := false
	// Print about and exit
	flagPrintAboutAndExit := false
	// Diagnostics quietness level
	flagSuppressDiagnostics := false
	// Hide command stdout
	flagSuppressStdout := false
	// Hide command stderr
	flagSuppressStderr := false
	// Get list of filesystem entities to watch from CLI
	var fsEntities stringListFlag
	// Patterns of pathnames to ignore
	var ignorePatterns stringListFlag
	// Files with patterns of pathnames to ignore (one per line)
	var ignoreFiles stringListFlag
	// Configuration file
	var confFile string
	// Reload app when conf changes
	var flagReloadEnabled bool = true
	//
	flags := flag.NewFlagSet(strings.ToLower(AppId), flag.ExitOnError)
	flags.Var(&fsEntities, "f", "File or dir to watch after")
	flags.StringVar(&confFile, "F", "", "File or dir to watch after")
	flags.BoolVar(&needClearScreenOnChanges, "c", needClearScreenOnChanges, "Clear screen before running command")
	flags.BoolVar(&runOnce, "1", runOnce, "Exit after executing command once")
	flags.BoolVar(&flagSuppressDiagnostics, "q", flagSuppressDiagnostics, "Suppress diagnostics")
	flags.BoolVar(&flagSuppressStdout, "O", flagSuppressStdout, "Hide command STDOUT")
	flags.BoolVar(&flagSuppressStderr, "E", flagSuppressStderr, "Hide command STDERR")
	flags.BoolVar(&flagPrintVersionAndExit, "version", flagPrintVersionAndExit, "Print version and exit")
	flags.BoolVar(&flagPrintAboutAndExit, "about", flagPrintAboutAndExit, "Print about info and exit")
	flags.BoolVar(&flagReloadEnabled, "R", flagReloadEnabled, "Disable app reload on conf file change")
	flags.Var(&ignorePatterns, "x", "Pattern to ignore.")
	flags.Var(&ignoreFiles, "X", "Files with patterns to ignore.\n"+
		`Please note: ".zzup.ignore" and ".rsync.ignore" auto-included`)
	flags.Parse(args)
	if flagSuppressDiagnostics {
		SetQuietness(incrementableInt(1))
	}
	if flagPrintVersionAndExit {
		fmt.Println(build_vars.GitRef)
		return
	}
	if flagPrintAboutAndExit {
		years := FirstPublicationYear
		currentYear := time.Now().Format("2006")
		if currentYear > years {
			years = fmt.Sprintf("%s-%s", years, currentYear)
		}
		fmt.Printf("%s version %s © %s %s\n", build_vars.AppName, build_vars.Version, years, build_vars.HomePage)
		return
	}
	// targets from conf file can be updated during reload,
	// while targets set in CLI should stay the same
	targetsFromCLI := fsEntities[0:]
	//
	// TODO: ?? load .env ??
	//
ConfReload:
	if confFile != "" {
		if confFileData, err := os.ReadFile(confFile); err != nil {
			Fatal(`Fail to read "%s": %s`, confFile, err)
		} else {
			var targetsFromFile []string
			confDataReader := bytes.NewReader(confFileData)
			if targetsFromFile, err = LoadConfData(confDataReader); err != nil {
				Fatal(`Fail to parse "%s": %s`, confFile, err)
			}
			if len(targetsFromFile) == 0 {
				Print(`"%s" defines no targets`, confFile)
			} else {
				fsEntities = append(targetsFromCLI, targetsFromFile...)
				Debug(`"%s" defines %d targets`, confFile, len(targetsFromFile))
			}
		}
	}
	//Print("XXX Run once: %v", runOnce)
	// Check that at least one FS entity and at least one word command are passed
	if len(fsEntities) < 1 || len(flags.Args()) < 1 {
		Fatal("Usage: fsex [options] -f<path> <command>")
	}
	// Deduplicate target list
	{
		targetRegistry := make(map[string]int)
		origLen := len(fsEntities)
		for i := 0; i < len(fsEntities); {
			if _, ok := targetRegistry[fsEntities[i]]; ok {
				fsEntities = append(fsEntities[:i], fsEntities[i+1:]...)
			} else {
				targetRegistry[fsEntities[i]] = 1
				i += 1
			}
		}
		if len(fsEntities) != origLen {
			Trace(`Target list deduplicated: %v`, fsEntities)
		}
	}
	//
	Print("Dir %v", fsEntities)

	// Remaining CLi args treated as command
	cmd := flags.Args()
	Print("Cmd %v", cmd)

	// End of CLI args parsing

	app := fsex{
		cmd:                      cmd,
		flagClearScreenOnChanges: needClearScreenOnChanges,
		flagSuppressStdout:       flagSuppressStdout,
		flagSuppressStderr:       flagSuppressStderr,
	}

	// Watcher for the conf file
	// Always created, initialized only if there's a confFile
	// and reload on conf change is enabled.
	var confWatch *fsnotify.Watcher
	{
		var err error
		if confWatch, err = fsnotify.NewWatcher(); err != nil {
			Fatal(`Platform error: %s`, err)
		} else if confFile != "" && flagReloadEnabled {
			if err = confWatch.Add(confFile); err != nil {
				Fatal(`Fail to watch "%s": %s`, confFile, err)
			}
		}
	}
	// Watcher for target files
	var watcher *fsnotify.Watcher
	{
		var err error
		if watcher, err = fsnotify.NewWatcher(); err != nil {
			Fatal(`Platform error: %s`, err)
		}
	}
	defer func() {
		var err error
		if err = watcher.Close(); err != nil {
			Fatal(`Fail to stop watch: %v`, err)
		}
		if confWatch != nil {
			if err = confWatch.Close(); err != nil {
				Fatal(`Fail to stop watch after conf file: %v`, err)
			}
		}
	}()

	var filter *fileFilterImpl
	reloadIgnoreFiles := func() error {
		next, err := loadIgnoreFilter(fsEntities, ignorePatterns, ignoreFiles, filter)
		if err != nil || next == filter {
			return err
		}
		if err := app.syncWatches(watcher, fsEntities, next, flagEnabledRecursiveWatch); err != nil {
			return err
		}
		filter = next
		return nil
	}
	if err := reloadIgnoreFiles(); err != nil {
		Fatal("Cannot initialize watches: %v", err)
	}

	// Number of events in last detected bunch
	nevents := 0
	// Number of events in last detected bunch
	nerrors := 0
	// Number of idle loops since last detected event
	nidle := 0
	// confUpdatesCount
	confUpdateCount := 0
	flagKeepRunning := true
	for flagKeepRunning {
		select {
		case <-stop:
			return
		case event, ok := <-confWatch.Events:
			if flagReloadEnabled && ok {
				Trace(`Conf modified: %v`, event)
				confUpdateCount++
				nidle = 0
			}
		case event, ok := <-watcher.Events:
			if ok {
				if event.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Remove|fsnotify.Rename) != 0 {
					if filter.Match(event.Name) {
						Debug(`"%s" ignored`, event.Name)
					} else {
						Trace(`Got %s`, event)
						nevents++
						//Print("E%06d %v", nevents, event)
						Debug("E%06d", nevents)
						if event.Op&(fsnotify.Remove|fsnotify.Rename) != 0 {
							delete(app.watchedPaths, event.Name)
						}
						if flagEnabledRecursiveWatch && event.Op&fsnotify.Create != 0 {
							var err error
							// Temp files can disappear faster than we check, so ignore errors
							if ok, err = IsDir(event.Name); err == nil && ok {
								err = watcher.Add(event.Name)
								if err != nil {
									Panic(err)
								}
								app.watchedPaths[event.Name] = true
							}
						}
						nidle = 0
					}
				}
			} else {
				Print("Events chan closed, finishing..")
				flagKeepRunning = false
			}
		case err, ok := <-watcher.Errors:
			if ok {
				Print(`Watch error: %v`, err)
				nerrors++
				nidle = 0
			} else {
				Print("Errors chan closed, finishing..")
				flagKeepRunning = false
			}
		default:
			// Can be within short pause between two events / errors
			// Do number of short sleeps until total sleep time exceeds timeout
			if nidle < 10 {
				// + 10 x 10us sleeps
				// = 100us idle
				time.Sleep(10 * time.Microsecond)
			} else if nidle < 19 {
				// 100us idle
				// + 9 x 100us sleeps
				// = 1ms idle
				time.Sleep(100 * time.Microsecond)
			} else if nidle < 28 {
				// 1ms idle
				// + 9 x 1ms sleeps
				// = 10ms idle
				time.Sleep(time.Millisecond)
			} else if nidle < 37 {
				// 10ms idle
				// + 9 x 10ms sleeps
				// = 100ms idle
				time.Sleep(10 * time.Millisecond)
			} else if nidle < 45 {
				// 100ms idle
				// + 8 * 50ms sleeps
				// = 500ms idle
				time.Sleep(50 * time.Millisecond)
			} else {
				if nidle == 45 {
					if nevents > 0 || nerrors > 0 {
						// TODO: pass info about changes
						app.execCommand()
						nevents = 0
						nerrors = 0
						if runOnce {
							flagKeepRunning = false
						} else if confUpdateCount == 0 {
							if err := reloadIgnoreFiles(); err != nil {
								Print("Keeping previous ignore rules: %v", err)
							}
						}
					}
					if confUpdateCount > 0 {
						confUpdateCount = 0
						goto ConfReload
					}
				} else {
					time.Sleep(100 * time.Millisecond)
				}
			}
			nidle++
		}
	}
	// When counters are non-zero
	// it means that main loop was interrupted without flush
	if nevents > 0 || nerrors > 0 {
		app.execCommand()
	}
}

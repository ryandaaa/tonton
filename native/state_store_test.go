package main

import (
	"bytes"
	"errors"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func putStateFixture(t *testing.T, dir, name string, b []byte) {
	t.Helper()
	if e := os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
		t.Fatal(e)
	}
}
func getStateFixture(t *testing.T, dir, name string) []byte {
	t.Helper()
	b, e := os.ReadFile(filepath.Join(dir, name))
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func assertStateBytes(t *testing.T, dir, name string, want []byte) {
	t.Helper()
	if got := getStateFixture(t, dir, name); !bytes.Equal(got, want) {
		t.Fatalf("%s modified: got %d bytes want %d", name, len(got), len(want))
	}
}
func TestStateLegacyMigrationAndBackup(t *testing.T) {
	dir := t.TempDir()
	raw := []byte(`{"Light":true,"Volume":0,"Rate":1.25,"Roots":["/synthetic"],"Files":["a","A"],"Saved":["a"],"Names":["Empty","Collection"],"Lists":null,"Pos":{"A":21.25,"a":3},"When":null,"Wide":true}`)
	putStateFixture(t, dir, statePrimary, raw)
	a := newApp(dir)
	if a.stateWarning != "" || a.Version != stateSchemaVersion || a.ThemeMode != "Light" || a.Volume != 0 || a.Rate != 1.25 || !a.Wide || a.Pos["A"] != 21.25 || a.Pos["a"] != 3 || a.Lists == nil || a.When == nil || len(a.Names) != 2 || len(a.Files) != 2 {
		t.Fatal("legacy data lost", a.stateWarning, a.state)
	}
	a.Lists["Collection"] = []string{"A", "a"}
	a.When["A"] = 12345
	a.save()
	if a.stateWriteFailed {
		t.Fatal(a.stateWarning)
	}
	assertStateBytes(t, dir, statePrevious, raw)
	first := getStateFixture(t, dir, statePrimary)
	b := newApp(dir)
	if b.Version != 1 || b.Volume != 0 || b.Pos["A"] != 21.25 || len(b.Lists["Collection"]) != 2 || b.When["A"] != 12345 {
		t.Fatal("state migration did not persist", b.state)
	}
	b.Volume = .5
	b.save()
	assertStateBytes(t, dir, statePrevious, first)
	if b.stateWriteFailed {
		t.Fatal(b.stateWarning)
	}
	// Historical predictable .tmp path belongs to nobody in this new writer.
	if e := os.Mkdir(filepath.Join(dir, "library.json.tmp"), 0700); e != nil {
		t.Fatal(e)
	}
	b.Volume = .4
	b.save()
	if b.stateWriteFailed {
		t.Fatal(b.stateWarning)
	}
	if info, e := os.Stat(filepath.Join(dir, "library.json.tmp")); e != nil || !info.IsDir() {
		t.Fatal("legacy temp altered", e)
	}
	// No unnecessary new generation when bytes are already persisted.
	old := getStateFixture(t, dir, statePrimary)
	priorGeneration := getStateFixture(t, dir, statePrevious)
	before, e := os.Stat(filepath.Join(dir, statePrimary))
	if e != nil {
		t.Fatal(e)
	}
	b.save()
	after, e := os.Stat(filepath.Join(dir, statePrimary))
	if e != nil || !os.SameFile(before, after) {
		t.Fatal("no-op save replaced primary", e)
	}
	assertStateBytes(t, dir, statePrimary, old)
	assertStateBytes(t, dir, statePrevious, priorGeneration)
}
func TestStateRecoverCorruptAndMissingPrimary(t *testing.T) {
	for _, mode := range []string{"corrupt", "missing", "corrupt backup"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			a := newApp(dir)
			a.Volume = .4
			a.Saved = []string{"old"}
			a.save()
			a.Volume = .8
			a.Saved = []string{"new"}
			a.save()
			old := getStateFixture(t, dir, statePrevious)
			latest := getStateFixture(t, dir, statePrimary)
			bad := []byte(`{"Volume":0.8, broken`)
			damaged := statePrimary
			if mode == "corrupt backup" {
				damaged = statePrevious
				putStateFixture(t, dir, damaged, bad)
			} else if mode == "missing" {
				if e := os.Remove(filepath.Join(dir, statePrimary)); e != nil {
					t.Fatal(e)
				}
			} else {
				putStateFixture(t, dir, damaged, bad)
			}
			r := newApp(dir)
			if r.stateWarning == "" || r.persistentStore.blocked {
				t.Fatal("recovery unavailable", r.stateWarning)
			}
			want := .4
			if mode == "corrupt backup" {
				want = .8
			}
			if r.Volume != want {
				t.Fatal("wrong recovered generation", r.Volume)
			}
			r.Rate = 1.5
			r.save()
			if r.stateWriteFailed {
				t.Fatal(r.stateWarning)
			}
			if mode != "missing" {
				paths, e := filepath.Glob(filepath.Join(dir, damaged+".corrupt-*"))
				if e != nil || len(paths) != 1 {
					t.Fatal("missing preserved damaged state", paths, e)
				}
				got, e := os.ReadFile(paths[0])
				if e != nil || !bytes.Equal(got, bad) {
					t.Fatal("damaged bytes not preserved", e)
				}
			}
			if mode == "corrupt backup" {
				assertStateBytes(t, dir, statePrevious, latest)
			} else {
				assertStateBytes(t, dir, statePrevious, old)
			}
			n := newApp(dir)
			if n.Volume != want || n.Rate != 1.5 || n.persistentStore.blocked {
				t.Fatal("recovery not durable", n.stateWarning)
			}
		})
	}
}
func TestStateUnknownNewerAndUnsafePreserved(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  []byte
	}{
		{"future version", []byte(`{"Version":99,"Volume":0.1}`)},
		{"unknown key", []byte(`{"Volume":0.1,"FutureSetting":{"retained":true}}`)},
		{"unknown nested key", []byte(`{"SubStyle":{"FutureSetting":"keep"}}`)},
		{"unknown backend", []byte(`{"PlaybackBackend":"Future"}`)},
		{"one malformed file", []byte(`{"Volume":`)},
		{"duplicate keys", []byte(`{"Volume":0.5,"volume":0.9}`)},
		{"case duplicate nested", []byte(`{"SubStyle":{"Size":32,"size":48}}`)},
		{"invalid value", []byte(`{"Rate":-1}`)},
		{"invalid root type", []byte(`null`)},
		{"trailing JSON", []byte(`{} {}`)},
		{"invalid UTF8", []byte{0xff}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			putStateFixture(t, dir, statePrimary, tc.raw)
			a := newApp(dir)
			if !a.persistentStore.blocked || a.stateWarning == "" || a.Lists == nil || a.Pos == nil || a.When == nil {
				t.Fatal("unsafe input accepted", a.stateWarning)
			}
			a.Saved = append(a.Saved, "synthetic")
			a.save()
			if !a.stateWriteFailed {
				t.Fatal("unsafe state overwrite not refused")
			}
			assertStateBytes(t, dir, statePrimary, tc.raw)
			if _, e := os.Lstat(filepath.Join(dir, statePrevious)); !os.IsNotExist(e) {
				t.Fatal("unexpected backup mutation", e)
			}
		})
	}
	// Valid prior generation can be viewed, but unknown/newer primary is
	// never quarantined or overwritten by an older application.
	dir := t.TempDir()
	a := newApp(dir)
	a.Volume = .3
	a.save()
	before := getStateFixture(t, dir, statePrevious)
	newer := []byte(`{"Version":2,"Volume":0.9,"future":"retain"}`)
	putStateFixture(t, dir, statePrimary, newer)
	b := newApp(dir)
	if b.Volume != .3 || !b.persistentStore.blocked || b.stateWarning == "" {
		t.Fatal("future state fallback wrong", b.stateWarning)
	}
	b.Volume = .4
	b.save()
	assertStateBytes(t, dir, statePrimary, newer)
	assertStateBytes(t, dir, statePrevious, before)
	if matches, _ := filepath.Glob(filepath.Join(dir, statePrimary+".corrupt-*")); len(matches) != 0 {
		t.Fatal("newer state treated as corrupt")
	}
}
func TestStateSymlinksOversizeAndLockRefusal(t *testing.T) {
	for _, which := range []string{statePrimary, statePrevious, stateLockFile} {
		t.Run(which, func(t *testing.T) {
			dir, targetDir := t.TempDir(), t.TempDir()
			a := newApp(dir)
			a.save()
			target := filepath.Join(targetDir, "user.json")
			original := []byte(`{"unrelated":true}`)
			if e := os.WriteFile(target, original, 0600); e != nil {
				t.Fatal(e)
			}
			if e := os.Remove(filepath.Join(dir, which)); e != nil {
				t.Fatal(e)
			}
			if e := os.Symlink(target, filepath.Join(dir, which)); e != nil {
				t.Skip("symlink unavailable", e)
			}
			b := newApp(dir)
			b.Volume = .25
			b.save()
			if !b.stateWriteFailed || b.stateWarning == "" {
				t.Fatal("unsafe path accepted")
			}
			if info, e := os.Lstat(filepath.Join(dir, which)); e != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Fatal("symlink removed", e)
			}
			assertStateBytes(t, targetDir, "user.json", original)
		})
	}
	dir := t.TempDir()
	a := newApp(dir)
	a.Volume = .6
	a.save()
	if e := os.Truncate(filepath.Join(dir, statePrimary), maxStateBytes+1); e != nil {
		t.Fatal(e)
	}
	b := newApp(dir)
	if b.Volume != .6 || !b.persistentStore.blocked {
		t.Fatal("oversize fallback failed", b.stateWarning)
	}
	b.Volume = .1
	b.save()
	if info, e := os.Stat(filepath.Join(dir, statePrimary)); e != nil || info.Size() != maxStateBytes+1 {
		t.Fatal("oversize original modified", e)
	}
	// Directory symlink must not be used as config root.
	target := t.TempDir()
	parent := t.TempDir()
	link := filepath.Join(parent, "tonton")
	if e := os.Symlink(target, link); e != nil {
		t.Skip("symlink unavailable", e)
	}
	c := newApp(link)
	c.save()
	if !c.stateWriteFailed {
		t.Fatal("config symlink accepted")
	}
	if _, e := os.Stat(filepath.Join(target, statePrimary)); !os.IsNotExist(e) {
		t.Fatal("symlink target written", e)
	}
}
func TestStateWriteFailurePreservesVerifiedGenerations(t *testing.T) {
	dir := t.TempDir()
	a := newApp(dir)
	a.Volume = .6
	a.save()
	old, newest := getStateFixture(t, dir, statePrevious), getStateFixture(t, dir, statePrimary)
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		if e := os.Chmod(dir, 0500); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
		a.Volume = .2
		a.save()
		if !a.stateWriteFailed {
			t.Fatal("read-only storage unexpectedly saved")
		}
		assertStateBytes(t, dir, statePrimary, newest)
		assertStateBytes(t, dir, statePrevious, old)
		if e := os.Chmod(dir, 0700); e != nil {
			t.Fatal(e)
		}
	} else {
		if e := os.Remove(filepath.Join(dir, stateLockFile)); e != nil {
			t.Fatal(e)
		}
		if e := os.Mkdir(filepath.Join(dir, stateLockFile), 0700); e != nil {
			t.Fatal(e)
		}
		a.Volume = .2
		a.save()
		if !a.stateWriteFailed {
			t.Fatal("directory lock unexpectedly accepted")
		}
		assertStateBytes(t, dir, statePrimary, newest)
		assertStateBytes(t, dir, statePrevious, old)
		if e := os.Remove(filepath.Join(dir, stateLockFile)); e != nil {
			t.Fatal(e)
		}
	}
	a.save()
	if a.stateWriteFailed || newApp(dir).Volume != .2 {
		t.Fatal("retry did not recover", a.stateWarning)
	}
	assertStateBytes(t, dir, statePrevious, newest)
	// Invalid in-memory values also cannot corrupt either generation.
	newest = getStateFixture(t, dir, statePrimary)
	old = getStateFixture(t, dir, statePrevious)
	a.Volume = math.Inf(1)
	a.save()
	if !a.stateWriteFailed {
		t.Fatal("invalid in-memory state accepted")
	}
	assertStateBytes(t, dir, statePrimary, newest)
	assertStateBytes(t, dir, statePrevious, old)
}
func TestStateOptimisticConflict(t *testing.T) {
	dir := t.TempDir()
	a := newApp(dir)
	a.Volume = .5
	a.save()
	b, c := newApp(dir), newApp(dir)
	b.Volume = .7
	b.save()
	if b.stateWriteFailed {
		t.Fatal(b.stateWarning)
	}
	newest, backup := getStateFixture(t, dir, statePrimary), getStateFixture(t, dir, statePrevious)
	c.Volume = .1
	c.save()
	if !c.stateWriteFailed || !c.persistentStore.blocked || !strings.Contains(c.stateWarning, "another process") {
		t.Fatal("stale snapshot accepted", c.stateWarning)
	}
	assertStateBytes(t, dir, statePrimary, newest)
	assertStateBytes(t, dir, statePrevious, backup)
	// Exact bytes copied to a new inode are still a changed generation.
	d := newApp(dir)
	tmp := filepath.Join(dir, "external.tmp")
	putStateFixture(t, dir, "external.tmp", newest)
	if e := os.Rename(tmp, filepath.Join(dir, statePrimary)); e != nil {
		t.Fatal(e)
	}
	d.Volume = .2
	d.save()
	if !d.stateWriteFailed {
		t.Fatal("same-byte external replacement not detected")
	}
	assertStateBytes(t, dir, statePrimary, newest)
}
func awaitStatePath(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if _, e := os.Stat(path); e == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("child state barrier not reached", filepath.Base(path))
}
func TestStateStoreProcessHelper(t *testing.T) {
	dir, role := os.Getenv("TONTON_STATE_TEST_DIR"), os.Getenv("TONTON_STATE_TEST_ROLE")
	if dir == "" || role == "" {
		t.Skip("child helper")
	}
	if role == "lock" {
		root, _, e := openStateRoot(dir)
		if e != nil {
			t.Fatal(e)
		}
		defer root.Close()
		lock, e := acquireStateLock(root)
		if e != nil {
			t.Fatal(e)
		}
		defer lock.Close()
		putStateFixture(t, dir, "ready-lock", []byte("ok"))
		awaitStatePath(t, filepath.Join(dir, "go-lock"))
		return
	}
	a := newApp(dir)
	putStateFixture(t, dir, "ready-"+role, []byte("ok"))
	awaitStatePath(t, filepath.Join(dir, "go-"+role))
	a.Volume = .2
	if role == "first" {
		a.Volume = .8
	}
	a.save()
	if role == "first" && a.stateWriteFailed {
		t.Fatal(a.stateWarning)
	}
	if role == "second" && (!a.stateWriteFailed || !strings.Contains(a.stateWarning, "another process")) {
		t.Fatal("stale child did not conflict", a.stateWarning)
	}
}
func TestStateConcurrentProcesses(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("platform lock not exercised here")
	}
	dir := t.TempDir()
	a := newApp(dir)
	a.Volume = .5
	a.save()
	child := func(role string) *exec.Cmd {
		t.Helper()
		exe, e := os.Executable()
		if e != nil {
			t.Fatal(e)
		}
		c := exec.Command(exe, "-test.run=^TestStateStoreProcessHelper$", "-test.v")
		c.Env = append(os.Environ(), "TONTON_STATE_TEST_DIR="+dir, "TONTON_STATE_TEST_ROLE="+role)
		var output bytes.Buffer
		c.Stdout = &output
		c.Stderr = &output
		if e = c.Start(); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() {
			if c.ProcessState == nil {
				_ = c.Process.Kill()
				_ = c.Wait()
			}
			if c.ProcessState != nil && !c.ProcessState.Success() {
				t.Log(role, output.String())
			}
		})
		awaitStatePath(t, filepath.Join(dir, "ready-"+role))
		return c
	}
	hold := child("lock")
	a.Volume = .4
	a.save()
	if !a.stateWriteFailed || a.persistentStore.blocked || !strings.Contains(a.stateWarning, "busy") {
		t.Fatal("kernel lock not enforced", a.stateWarning)
	}
	putStateFixture(t, dir, "go-lock", []byte("ok"))
	if e := hold.Wait(); e != nil {
		t.Fatal(e)
	}
	a.save()
	if a.stateWriteFailed {
		t.Fatal(a.stateWarning)
	}
	first := child("first")
	second := child("second")
	putStateFixture(t, dir, "go-first", []byte("ok"))
	if e := first.Wait(); e != nil {
		t.Fatal(e)
	}
	newest, backup := getStateFixture(t, dir, statePrimary), getStateFixture(t, dir, statePrevious)
	putStateFixture(t, dir, "go-second", []byte("ok"))
	if e := second.Wait(); e != nil {
		t.Fatal(e)
	}
	assertStateBytes(t, dir, statePrimary, newest)
	assertStateBytes(t, dir, statePrevious, backup)
	if got := newApp(dir).Volume; got != .8 {
		t.Fatal("wrong writer won", got)
	}
}
func TestStateWarningNativeIndependent(t *testing.T) {
	dir := t.TempDir()
	putStateFixture(t, dir, statePrimary, []byte("{bad"))
	a := newApp(dir)
	a.notice = "Synthetic playback notice"
	tt := ui.NewTester(a.view, 1024, 720)
	if _, ok := tt.Find("Library settings warning"); !ok {
		t.Fatal("state warning missing")
	}
	a.nav("Settings")
	tt.Frame()
	if _, ok := tt.Find("Library settings warning"); !ok {
		t.Fatal("warning disappeared on navigation")
	}
	if a.notice != "Synthetic playback notice" {
		t.Fatal("state warning replaced other notice")
	}
	if shot := os.Getenv("TONTON_STATE_WARNING_SHOT"); shot != "" {
		f, e := os.Create(shot)
		if e != nil {
			t.Fatal(e)
		}
		if e = png.Encode(f, tt.Image()); e != nil {
			f.Close()
			t.Fatal(e)
		}
		if e = f.Close(); e != nil {
			t.Fatal(e)
		}
	}
}
func TestStateValidationLimits(t *testing.T) {
	for _, raw := range []string{`{"Roots":[""]}`, `{"Pos":{"one":-1}}`, `{"When":{"one":-1}}`, `{"Volume":3}`, `{"Zoom":100}`} {
		if _, e := decodeState([]byte(raw)); e == nil {
			t.Fatal("accepted malformed state", raw)
		}
	}
	// Distinct map path keys are legitimate on case-sensitive systems.
	v, e := decodeState([]byte(`{"Pos":{"a":1,"A":2},"Lists":null,"When":null}`))
	if e != nil || v.Pos["a"] != 1 || v.Pos["A"] != 2 || v.Lists == nil || v.When == nil {
		t.Fatal(v, e)
	}
	if _, e = decodeState([]byte(`{"NewField":true}`)); !errors.Is(e, errStateFuture) {
		t.Fatal(e)
	}
}

func TestStateBudgetAndFIFO(t *testing.T) {
	// One shared string produces a pathological >32 MiB escaped JSON
	// projection without allocating that massive output in the test.
	value := defaultState()
	value.Files = make([]string, 500)
	path := strings.Repeat("<", maxStatePathBytes)
	for i := range value.Files {
		value.Files[i] = path
	}
	if _, e := encodeState(value); e == nil {
		t.Fatal("aggregate encoded budget not enforced")
	}
	// UTF-8 paths and literal punctuation roundtrip exactly.
	value.Files = []string{"unicode/日本語<>&.mkv", "line\nname", "A", "a"}
	data, e := encodeState(value)
	if e != nil {
		t.Fatal(e)
	}
	round, e := decodeState(data)
	if e != nil || len(round.Files) != len(value.Files) {
		t.Fatal(e)
	}
	for i, p := range value.Files {
		if round.Files[i] != p {
			t.Fatal("path altered")
		}
	}
	if _, e = exec.LookPath("mkfifo"); e != nil {
		t.Skip("FIFO utility unavailable")
	}
	dir := t.TempDir()
	if b, e := exec.Command("mkfifo", filepath.Join(dir, statePrimary)).CombinedOutput(); e != nil {
		t.Skip("FIFO could not be created", e, string(b))
	}
	done := make(chan *app, 1)
	go func() { done <- newApp(dir) }()
	var a *app
	select {
	case a = <-done:
	case <-time.After(time.Second):
		t.Fatal("state reader blocked on FIFO")
	}
	if !a.persistentStore.blocked {
		t.Fatal("FIFO was accepted")
	}
	a.save()
	if info, e := os.Lstat(filepath.Join(dir, statePrimary)); e != nil || info.Mode()&os.ModeNamedPipe == 0 {
		t.Fatal("FIFO was removed", e)
	}
}

func TestStateCurrentBackendAndMovedConfig(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "settings")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	raw := []byte(`{"PlaybackBackend":"Advanced","HardwareDecode":"Off","SubStyle":{"Size":50,"Position":85,"Color":"#FFFF00","Background":"#80000000","Encoding":"CP1252","OverrideASS":true}}`)
	putStateFixture(t, dir, statePrimary, raw)
	a := newApp(dir)
	if a.stateWarning != "" || a.PlaybackBackend != "Advanced" || a.HardwareDecode != "Off" || a.SubStyle.Size != 50 || a.SubStyle.Encoding != "CP1252" || !a.SubStyle.OverrideASS {
		t.Fatal(a.stateWarning, a.state)
	}
	a.save()
	if a.stateWriteFailed {
		t.Fatal(a.stateWarning)
	}
	old := getStateFixture(t, dir, statePrimary)
	backup := getStateFixture(t, dir, statePrevious)
	moved := filepath.Join(parent, "moved-settings")
	if e := os.Rename(dir, moved); e != nil {
		t.Skip("directory move unavailable", e)
	}
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	putStateFixture(t, dir, statePrimary, old)
	putStateFixture(t, dir, statePrevious, backup)
	a.Volume = .1
	a.save()
	if !a.stateWriteFailed || !a.persistentStore.blocked {
		t.Fatal("replacement settings directory accepted")
	}
	for _, folder := range []string{dir, moved} {
		assertStateBytes(t, folder, statePrimary, old)
		assertStateBytes(t, folder, statePrevious, backup)
	}
}

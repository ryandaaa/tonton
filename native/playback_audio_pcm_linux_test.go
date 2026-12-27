//go:build linux && (amd64 || arm64)

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const pulseMarkerA = 431
const pulseMarkerB = 997
const pulseMarkerExternal = 1673

type privatePulse struct{ dir, socket string }

func (p privatePulse) command(ctx context.Context, tool string, args ...string) *exec.Cmd {
	switch tool {
	case "pactl":
		args = append([]string{"--server=unix:" + p.socket}, args...)
	case "parec":
		args = append([]string{"--server=unix:" + p.socket}, args...)
	}
	return exec.CommandContext(ctx, tool, args...)
}
func (p privatePulse) pactl(t *testing.T, args ...string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	b, e := p.command(ctx, "pactl", args...).CombinedOutput()
	if e != nil {
		t.Fatalf("private pactl %v: %v %s", args, e, b)
	}
	return b
}
func newPrivatePulse(t *testing.T) privatePulse {
	t.Helper()
	for _, tool := range []string{"pulseaudio", "pactl", "parec", "ffmpeg"} {
		if _, e := exec.LookPath(tool); e != nil {
			t.Fatal("missing virtual PCM tool", tool)
		}
	}
	base := os.Getenv("TONTON_PULSE_TEST_DIR")
	if base == "" {
		t.Fatal("set TONTON_PULSE_TEST_DIR to a disposable workspace directory")
	}
	base, e := filepath.Abs(base)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.MkdirAll(base, 0700); e != nil {
		t.Fatal(e)
	}
	dir, e := os.MkdirTemp(base, "pa-")
	if e != nil {
		t.Fatal(e)
	}
	p := privatePulse{dir: dir, socket: filepath.Join(dir, "native")}
	if len(p.socket) > 100 {
		t.Fatal("private PulseAudio socket path is too long; choose a shorter test directory")
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	for _, name := range []string{"run", "state", "home", "config", "cache"} {
		if e = os.Mkdir(filepath.Join(dir, name), 0700); e != nil {
			t.Fatal(e)
		}
	}
	cookie := filepath.Join(dir, "cookie")
	secret := make([]byte, 256)
	if _, e = rand.Read(secret); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(cookie, secret, 0600); e != nil {
		t.Fatal(e)
	}
	clientConfig := filepath.Join(dir, "client.conf")
	if e = os.WriteFile(clientConfig, []byte("autospawn = no\nenable-shm = no\ndefault-server = unix:"+p.socket+"\n"), 0600); e != nil {
		t.Fatal(e)
	}
	alsaConfig := filepath.Join(dir, "alsa.conf")
	// If mpv ever falls back from the private Pulse server, the ALSA
	// default cannot target a physical card during this opt-in gate.
	if e = os.WriteFile(alsaConfig, []byte("pcm.!default { type null }\n"), 0600); e != nil {
		t.Fatal(e)
	}
	// Prevent discovery or autospawn of an existing host audio instance.
	// All runtime/config/cookie state belongs to this disposable directory.
	for key, val := range map[string]string{
		"HOME":                     filepath.Join(dir, "home"),
		"XDG_RUNTIME_DIR":          filepath.Join(dir, "run"),
		"XDG_CONFIG_HOME":          filepath.Join(dir, "config"),
		"XDG_CACHE_HOME":           filepath.Join(dir, "cache"),
		"PULSE_STATE_PATH":         filepath.Join(dir, "state"),
		"PULSE_RUNTIME_PATH":       filepath.Join(dir, "run"),
		"PULSE_SERVER":             "unix:" + p.socket,
		"PULSE_COOKIE":             cookie,
		"PULSE_CLIENTCONFIG":       clientConfig,
		"PIPEWIRE_RUNTIME_DIR":     filepath.Join(dir, "run"),
		"ALSA_CONFIG_PATH":         alsaConfig,
		"JACK_NO_START_SERVER":     "1",
		"SDL_AUDIODRIVER":          "dummy",
		"DBUS_SESSION_BUS_ADDRESS": "unix:path=" + filepath.Join(dir, "absent-bus"),
		"DBUS_SYSTEM_BUS_ADDRESS":  "unix:path=" + filepath.Join(dir, "absent-bus"),
	} {
		t.Setenv(key, val)
	}
	// Empty overrides are not necessarily equivalent to absent overrides
	// in libpulse. Let the private server choose its own default sink.
	for _, key := range []string{"PULSE_SINK", "PULSE_SOURCE"} {
		t.Setenv(key, "") // registers restoration of the original environment
		if e := os.Unsetenv(key); e != nil {
			t.Fatal(e)
		}
	}
	logPath := filepath.Join(dir, "server.log")
	server := exec.Command("pulseaudio", "-n", "--daemonize=no", "--exit-idle-time=-1", "--use-pid-file=no", "--disable-shm=yes", "--realtime=no", "--high-priority=no", "--log-level=warn", "--log-target=file:"+logPath,
		"-L", "module-native-protocol-unix socket="+p.socket+" auth-cookie="+cookie+" auth-cookie-enabled=1 auth-anonymous=0",
		"-L", "module-null-sink sink_name=tonton_pcm_a sink_properties=device.description=Tonton-PCM-A rate=48000 channels=2",
		"-L", "module-null-sink sink_name=tonton_pcm_b sink_properties=device.description=Tonton-PCM-B rate=48000 channels=2",
	)
	var errors bytes.Buffer
	server.Stdout = &errors
	server.Stderr = &errors
	if e = server.Start(); e != nil {
		t.Fatal(e)
	}
	serverDone := make(chan error, 1)
	go func() { serverDone <- server.Wait() }()
	t.Cleanup(func() {
		_ = server.Process.Signal(os.Interrupt)
		select {
		case <-serverDone:
		case <-time.After(time.Second):
			_ = server.Process.Kill()
			select {
			case <-serverDone:
			case <-time.After(time.Second):
			}
		}
	})
	// Wait only for our private socket, never a default audio service.
	deadline := time.Now().Add(5 * time.Second)
	var last []byte
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		last, e = p.command(ctx, "pactl", "info").CombinedOutput()
		cancel()
		if e == nil && strings.Contains(string(last), p.socket) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if e != nil || !strings.Contains(string(last), p.socket) {
		log, _ := os.ReadFile(logPath)
		t.Fatalf("private PulseAudio socket unavailable: %v %s\n%s", e, last, log)
	}
	// Explicit private sinks; no automatic module loading or host devices.
	sinks := string(p.pactl(t, "list", "short", "sinks"))
	if !strings.Contains(sinks, "tonton_pcm_a") || !strings.Contains(sinks, "tonton_pcm_b") || len(strings.FieldsFunc(strings.TrimSpace(sinks), func(r rune) bool { return r == '\n' })) != 2 {
		t.Fatal("expected exactly two private null sinks", sinks)
	}
	p.pactl(t, "set-default-sink", "tonton_pcm_a")
	t.Log("private PulseAudio started with exactly two clocked null sinks")
	return p
}

type pulseSpectrum struct{ RMS, A, B, External float64 }

func spectrumPCM(data []byte) pulseSpectrum {
	n := len(data) / 2
	if n == 0 {
		return pulseSpectrum{}
	}
	var sq float64
	target := []float64{pulseMarkerA, pulseMarkerB, pulseMarkerExternal}
	sums := make([]float64, len(target))
	sins := make([]float64, len(target))
	for i := 0; i < n; i++ {
		v := float64(int16(binary.LittleEndian.Uint16(data[2*i:])))
		sq += v * v
		for k, f := range target {
			phase := 2 * math.Pi * f * float64(i) / 48000
			sums[k] += v * math.Cos(phase)
			sins[k] += v * math.Sin(phase)
		}
	}
	amp := func(k int) float64 { return 2 * math.Hypot(sums[k], sins[k]) / float64(n) }
	return pulseSpectrum{RMS: math.Sqrt(sq / float64(n)), A: amp(0), B: amp(1), External: amp(2)}
}
func (p privatePulse) monitor(ctx context.Context, sink string) (pulseSpectrum, error) {
	cmd := p.command(ctx, "parec", "--raw", "--format=s16le", "--rate=48000", "--channels=1", "--latency-msec=50", "--device="+sink+".monitor")
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		return pulseSpectrum{}, e
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if e = cmd.Start(); e != nil {
		return pulseSpectrum{}, e
	}
	// Exactly half a second of captured PCM from the monitor. The capture
	// itself has a hard timeout and is never saved as media.
	raw := make([]byte, 48000)
	_, e = io.ReadFull(pipe, raw)
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if e != nil {
		return pulseSpectrum{}, fmt.Errorf("monitor %s: %w (%s)", sink, e, stderr.String())
	}
	return spectrumPCM(raw), nil
}
func (p privatePulse) capturePair(t *testing.T) (pulseSpectrum, pulseSpectrum) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type result struct {
		idx      int
		spectrum pulseSpectrum
		err      error
	}
	done := make(chan result, 2)
	for i, sink := range []string{"tonton_pcm_a", "tonton_pcm_b"} {
		go func(i int, s string) { v, e := p.monitor(ctx, s); done <- result{i, v, e} }(i, sink)
	}
	var out [2]pulseSpectrum
	for range 2 {
		r := <-done
		if r.err != nil {
			t.Fatal(r.err)
		}
		out[r.idx] = r.spectrum
	}
	return out[0], out[1]
}
func verifyPulseTone(t *testing.T, label string, p privatePulse, activeA bool, expected int) {
	t.Helper()
	// Drain any previous device/track buffer before starting both monitors.
	time.Sleep(350 * time.Millisecond)
	a, b := p.capturePair(t)
	active, inactive := a, b
	if !activeA {
		active, inactive = b, a
	}
	wanted, other := active.A, max(active.B, active.External)
	if expected == pulseMarkerB {
		wanted, other = active.B, max(active.A, active.External)
	}
	if expected == pulseMarkerExternal {
		wanted, other = active.External, max(active.A, active.B)
	}
	t.Logf("%s: sink A RMS %.1f tones %.1f/%.1f/%.1f; sink B RMS %.1f tones %.1f/%.1f/%.1f", label, a.RMS, a.A, a.B, a.External, b.RMS, b.A, b.B, b.External)
	if active.RMS < 150 || wanted < 120 || wanted < 8*max(other, 1) || inactive.RMS > max(25, active.RMS*.08) {
		t.Fatalf("%s: decoded PCM not confined to expected sink/frequency (wanted %.1f other %.1f inactive RMS %.1f)", label, wanted, other, inactive.RMS)
	}
}
func verifyPulseInput(t *testing.T, p privatePulse, wantName string) {
	t.Helper()
	type sink struct {
		Index int    `json:"index"`
		Name  string `json:"name"`
	}
	type input struct {
		Sink int `json:"sink"`
	}
	deadline := time.Now().Add(5 * time.Second)
	var sinks []sink
	var inputs []input
	for time.Now().Before(deadline) {
		sinks = nil
		inputs = nil
		if e := json.Unmarshal(p.pactl(t, "--format=json", "list", "sinks"), &sinks); e != nil {
			t.Fatal(e)
		}
		if e := json.Unmarshal(p.pactl(t, "--format=json", "list", "sink-inputs"), &inputs); e != nil {
			t.Fatal(e)
		}
		idx := -1
		for _, s := range sinks {
			if s.Name == wantName {
				idx = s.Index
			}
		}
		if idx >= 0 && len(inputs) == 1 && inputs[0].Sink == idx {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("expected one private input routed to %s: sinks=%v inputs=%v", wantName, sinks, inputs)
}
func pulseFixture(t *testing.T, dir string) (string, string) {
	t.Helper()
	path, external := filepath.Join(dir, "pcm-fixture.mkv"), filepath.Join(dir, "pcm-external.wav")
	// Single non-musical constant markers; no copyrighted music/audio.
	args := []string{"-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=black:s=160x90:r=12", "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=%d:sample_rate=48000", pulseMarkerA), "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=%d:sample_rate=48000", pulseMarkerB),
		"-map", "0:v:0", "-map", "1:a:0", "-map", "2:a:0", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2", "-c:a", "pcm_s16le", "-metadata:s:a:0", "title=Marker A", "-metadata:s:a:1", "title=Marker B", "-t", "60", path}
	if b, e := exec.Command("ffmpeg", args...).CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	if b, e := exec.Command("ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=%d:sample_rate=48000", pulseMarkerExternal), "-t", "60", "-c:a", "pcm_s16le", external).CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	return path, external
}

func TestAudioOutputPCM(t *testing.T) {
	if os.Getenv("TONTON_PULSE_PCM_TEST") != "1" {
		t.Skip("opt-in private virtual PCM gate")
	}
	pserver := newPrivatePulse(t)
	t.Setenv("TONTON_BACKEND", "mpv")
	t.Setenv("TONTON_MPV_NULL_AUDIO", "")
	t.Setenv("TONTON_MPV_RENDERER", "sw")
	if !advancedPlaybackAvailable() {
		t.Fatal("libmpv required")
	}
	dir := t.TempDir()
	path, external := pulseFixture(t, dir)
	original, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Restrict only this disposable test to the isolated Pulse server.
	// "auto" chooses the default device *and* driver; the normal application's
	// driver order is platform-dependent (ALSA null is also deliberately
	// valid in the sandbox). It must not affect the private-server assertion.
	player, e := openAdvancedPlaybackDriver(path, false, "Off", "pulse")
	if e != nil {
		t.Fatal(e)
	}
	a := newApp(dir)
	a.p = player
	a.now = path
	a.items[path] = film{Name: "Synthetic PCM markers", Seconds: 60}
	a.motion = time.Now()
	t.Cleanup(func() {
		a.stop()
		if q, ok := player.(asynchronousClosePlayer); ok {
			select {
			case <-q.ClosedDone():
			case <-time.After(4 * time.Second):
				t.Error("decoder failed to close")
			}
		}
	})
	tt := ui.NewTester(a.view, 1024, 720)
	outputs, ok := player.(audioOutputControls)
	if !ok {
		t.Fatal("output control missing")
	}
	advanced := player.(advancedControls)
	matrixWait(t, a, tt, 8*time.Second, "initial paused frame and private outputs", func() bool {
		return player.Ready() && audioOutputListed(outputs.AudioOutputs(), "pulse/tonton_pcm_a") && audioOutputListed(outputs.AudioOutputs(), "pulse/tonton_pcm_b")
	})
	t.Logf("enumerated output devices: %+v", outputs.AudioOutputs())
	if player.Playing() {
		t.Fatal("test must not play before selecting private output")
	}
	if outputs.SelectAudioOutput("null") || outputs.SelectAudioOutput("pulse/not-discovered") {
		t.Fatal("arbitrary output accepted")
	}
	devices := outputs.AudioOutputs()
	if len(devices) > 0 {
		devices[0].ID = "modified"
	}
	if slices.ContainsFunc(outputs.AudioOutputs(), func(v audioOutputDevice) bool { return v.ID == "modified" }) {
		t.Fatal("published snapshot mutable")
	}
	idA, idB := "pulse/tonton_pcm_a", "pulse/tonton_pcm_b"
	// Explicit private route before starting actual audio; host sound is
	// neither requested nor captured by this test.
	if !outputs.SelectAudioOutput(idA) {
		t.Fatal("route A failed")
	}
	matrixWait(t, a, tt, 5*time.Second, "private route A", func() bool { return outputs.RequestedAudioOutput() == idA })
	player.SetVolume(.75)
	player.Play()
	matrixWait(t, a, tt, 5*time.Second, "first real audio and playback clock", func() bool { return player.Position() > 700*time.Millisecond && outputs.AudioOutputDriver() == "pulse" })
	verifyPulseInput(t, pserver, "tonton_pcm_a")
	verifyPulseTone(t, "default embedded marker A", pserver, true, pulseMarkerA)
	var ids []int64
	for _, tr := range advanced.Tracks() {
		if tr.Kind == "audio" && !tr.External {
			ids = append(ids, tr.ID)
		}
	}
	if len(ids) != 2 {
		t.Fatal("embedded track count", ids)
	}
	if !advanced.SelectTrack("audio", ids[1]) {
		t.Fatal("second track rejected")
	}
	matrixWait(t, a, tt, 5*time.Second, "second embedded track", func() bool { return selectedAdvanced(advanced, "audio", ids[1], false) })
	verifyPulseTone(t, "embedded marker B on sink A", pserver, true, pulseMarkerB)
	// Exercise the actual native menu for switching the output to the other
	// discovered device, not merely writing an mpv property from test code.
	a.popup("Audio & subtitles", "", 620, 220)
	tt.Advance(250 * time.Millisecond)
	if err := tt.Click("Audio output"); err != nil {
		t.Fatal("audio output submenu", err)
	}
	tt.Advance(250 * time.Millisecond)
	nameB := ""
	for _, row := range outputs.AudioOutputs() {
		if row.ID == idB {
			nameB = row.Name
		}
	}
	if nameB == "" {
		t.Fatal("missing named output B")
	}
	if err := tt.Click(nameB); err != nil {
		t.Fatal("select output B via menu", err)
	}
	matrixWait(t, a, tt, 5*time.Second, "native selected route B", func() bool { return outputs.RequestedAudioOutput() == idB && outputs.AudioOutputDriver() == "pulse" })
	verifyPulseInput(t, pserver, "tonton_pcm_b")
	verifyPulseTone(t, "embedded marker B on sink B after live route", pserver, false, pulseMarkerB)
	if !advanced.AddExternalAudio(external) {
		t.Fatal("external audio rejected")
	}
	matrixWait(t, a, tt, 5*time.Second, "external marker selected", func() bool { return selectedAdvanced(advanced, "audio", 0, true) })
	verifyPulseTone(t, "external marker on sink B", pserver, false, pulseMarkerExternal)
	if !advanced.OriginalAudio() {
		t.Fatal("restore original rejected")
	}
	matrixWait(t, a, tt, 5*time.Second, "original embedded marker restored", func() bool { return selectedAdvanced(advanced, "audio", ids[1], false) })
	verifyPulseTone(t, "restored embedded marker B on sink B", pserver, false, pulseMarkerB)
	if !outputs.SelectAudioOutput("auto") {
		t.Fatal("Default output rejected")
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("Default selection diagnostics: requested=%q current driver=%q", outputs.RequestedAudioOutput(), outputs.AudioOutputDriver())
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			b, err := pserver.command(ctx, "pactl", "list", "short", "sink-inputs").CombinedOutput()
			t.Logf("Private sink inputs: %v %s", err, b)
		}
	})
	matrixWait(t, a, tt, 5*time.Second, "Default route", func() bool { return outputs.RequestedAudioOutput() == "auto" && outputs.AudioOutputDriver() == "pulse" })
	t.Logf("Default selected: requested=%q current driver=%q", outputs.RequestedAudioOutput(), outputs.AudioOutputDriver())
	verifyPulseInput(t, pserver, "tonton_pcm_a")
	verifyPulseTone(t, "Default route restored marker B on sink A", pserver, true, pulseMarkerB)
	// The actual player mute keyboard action must silence both outputs
	// without changing the selected track or stopping playback.
	tt.Key(0, ui.KeyM)
	if a.Volume != 0 {
		t.Fatal("mute shortcut did not change player volume")
	}
	time.Sleep(350 * time.Millisecond)
	silentA, silentB := pserver.capturePair(t)
	t.Logf("mute actual PCM: sink A RMS %.1f; sink B RMS %.1f", silentA.RMS, silentB.RMS)
	if silentA.RMS > 25 || silentB.RMS > 25 {
		t.Fatal("mute left audible virtual PCM")
	}
	tt.Key(0, ui.KeyM)
	if math.Abs(a.Volume-.75) > .001 {
		t.Fatal("unmute did not restore prior volume")
	}
	verifyPulseTone(t, "unmute restored marker B on sink A", pserver, true, pulseMarkerB)

	// Simulate removal of the explicitly selected private output. The test
	// never touches a host sink, nor assumes that an OS won't independently
	// reroute its audio. Verify the list updates and the user can recover
	// actual PCM using the native Default menu without reopening the film.
	if !outputs.SelectAudioOutput(idB) {
		t.Fatal("select disposable output before removal")
	}
	matrixWait(t, a, tt, 5*time.Second, "disposable route B selected", func() bool {
		return outputs.RequestedAudioOutput() == idB && outputs.AudioOutputDriver() == "pulse"
	})
	verifyPulseInput(t, pserver, "tonton_pcm_b")
	moduleB := ""
	for _, row := range strings.Split(string(pserver.pactl(t, "list", "short", "modules")), "\n") {
		fields := strings.Fields(row)
		if len(fields) >= 3 && fields[1] == "module-null-sink" && strings.Contains(row, "sink_name=tonton_pcm_b ") {
			moduleB = fields[0]
			break
		}
	}
	if moduleB == "" {
		t.Fatal("could not identify private sink B module")
	}
	pserver.pactl(t, "unload-module", moduleB)
	matrixWait(t, a, tt, 8*time.Second, "removed output absent from discovered list", func() bool {
		return !audioOutputListed(outputs.AudioOutputs(), idB)
	})
	if outputs.SelectAudioOutput(idB) {
		t.Fatal("removed output still accepted")
	}
	a.popup("Audio output list", "", 620, 220)
	tt.Advance(250 * time.Millisecond)
	if outputs.RequestedAudioOutput() == idB && !strings.Contains(strings.Join(tt.Texts(), " "), "Selected output is no longer available") {
		t.Fatal("missing recovery hint for explicitly removed output")
	}
	if err := tt.Click("Default"); err != nil {
		t.Fatal("recover through native Default menu", err)
	}
	matrixWait(t, a, tt, 8*time.Second, "Default route after removal", func() bool {
		return outputs.RequestedAudioOutput() == "auto" && outputs.AudioOutputDriver() == "pulse"
	})
	verifyPulseInput(t, pserver, "tonton_pcm_a")
	time.Sleep(350 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	recovered, captureErr := pserver.monitor(ctx, "tonton_pcm_a")
	cancel()
	t.Logf("removed output recovered on private sink A: RMS %.1f marker B %.1f", recovered.RMS, recovered.B)
	if captureErr != nil || recovered.RMS < 150 || recovered.B < 120 || recovered.B < 8*max(1, recovered.A, recovered.External) {
		t.Fatalf("no actual recovered PCM: %+v %v", recovered, captureErr)
	}
	pserver.pactl(t, "load-module", "module-null-sink", "sink_name=tonton_pcm_b", "sink_properties=device.description=Tonton-PCM-B", "rate=48000", "channels=2")
	matrixWait(t, a, tt, 8*time.Second, "reconnected private sink rediscovered", func() bool {
		return audioOutputListed(outputs.AudioOutputs(), idB)
	})
	if !outputs.SelectAudioOutput(idB) {
		t.Fatal("reconnected output not selectable")
	}
	matrixWait(t, a, tt, 8*time.Second, "reconnected private route B", func() bool {
		return outputs.RequestedAudioOutput() == idB && outputs.AudioOutputDriver() == "pulse"
	})
	verifyPulseInput(t, pserver, "tonton_pcm_b")
	verifyPulseTone(t, "reconnected sink B", pserver, false, pulseMarkerB)

	if a.p != player || !player.Playing() || a.temp != "" {
		t.Fatal("output/track switch recreated player or temporary media")
	}
	now, e := os.Stat(path)
	if e != nil || !os.SameFile(original, now) || original.Size() != now.Size() || !original.ModTime().Equal(now.ModTime()) {
		t.Fatal("synthetic original changed", e)
	}
	t.Log("virtual PCM routing and real decoded track changes verified; no physical speakers or GPU tested")
}

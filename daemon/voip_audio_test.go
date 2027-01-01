package main

import (
	"math"
	"testing"
)

func TestParseSinkInputForPID(t *testing.T) {
	sample := `Sink Input #47
	Driver: protocol-native.c
	Owner Module: 15
	Client: 105
	Sink: 1
	Corked: no
	Mute: no
	Properties:
		media.name = "Other Stream"
		application.process.id = "11111"

Sink Input #48
	Driver: protocol-native.c
	Owner Module: 15
	Client: 106
	Sink: 1
	Corked: no
	Mute: no
	Properties:
		media.name = "FishWhatsApp Call"
		application.name = "pacat"
		application.process.id = "51165"
		policy.group = "player"
`
	idx, sink, ok := parseSinkInputForPID(sample, 51165)
	if !ok {
		t.Fatalf("expected to find sink input for pid 51165")
	}
	if idx != "48" || sink != "1" {
		t.Fatalf("got idx=%q sink=%q, want idx=\"48\" sink=\"1\"", idx, sink)
	}

	if _, _, ok := parseSinkInputForPID(sample, 99999); ok {
		t.Fatalf("did not expect to match nonexistent pid")
	}
}

func TestParsePrimaryOutputSinkID(t *testing.T) {
	sample := `0	sink.primary_output	module-droid-card.c	s24le 2ch 48000Hz	SUSPENDED
1	sink.deep_buffer	module-droid-card.c	s24le 2ch 48000Hz	RUNNING
2	sink.null	module-null-sink.c	s16le 2ch 48000Hz	SUSPENDED
`
	if got := parsePrimaryOutputSinkID(sample); got != "0" {
		t.Fatalf("got %q, want \"0\"", got)
	}
	if got := parsePrimaryOutputSinkID("1\tsink.null\tmodule-null-sink.c\n"); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}

func TestBuildRingbackCycle(t *testing.T) {
	const rate = 16000
	cycle := buildRingbackCycle(rate)
	if len(cycle) != rate*4 {
		t.Fatalf("got %d samples, want %d", len(cycle), rate*4)
	}
	// Tone section (first 1.0s) must have non-zero energy and stay bounded
	var toneSumSq float64
	for i := 0; i < rate; i++ {
		s := float64(cycle[i])
		if math.Abs(s) > 0.25 {
			t.Fatalf("sample %d amplitude %f exceeds expected bound", i, s)
		}
		toneSumSq += s * s
	}
	rms := math.Sqrt(toneSumSq / float64(rate))
	if rms < 0.10 {
		t.Fatalf("expected audible tone RMS >= 0.10, got %f", rms)
	}
	// Smooth edges should start near zero
	if math.Abs(float64(cycle[0])) > 1e-6 {
		t.Fatalf("expected zero-crossing start sample, got %f", cycle[0])
	}
	// Silence section (last 3.0s) must be silent
	for i := rate; i < len(cycle); i++ {
		if cycle[i] != 0 {
			t.Fatalf("expected silence at sample %d, got %f", i, cycle[i])
		}
	}
}

func TestBuildEndTonePCM(t *testing.T) {
	rejected := buildEndTonePCM(16000, false)
	if len(rejected) != 16000*750/1000 {
		t.Fatalf("unexpected rejected tone length: %d", len(rejected))
	}
	answered := buildEndTonePCM(16000, true)
	if len(answered) != 16000*430/1000 {
		t.Fatalf("unexpected answered disconnect tone length: %d", len(answered))
	}
	bytes := pcmFloat32ToBytes([]float32{2.0, -2.0, 0.0})
	if len(bytes) != 12 {
		t.Fatalf("expected 12 bytes, got %d", len(bytes))
	}
}

func TestClampCallVolumeAndScaledPCM(t *testing.T) {
	if got := clampCallVolume(0); got != minCallVolPct {
		t.Fatalf("clampCallVolume(0) = %d, want %d", got, minCallVolPct)
	}
	if got := clampCallVolume(150); got != maxCallVolPct {
		t.Fatalf("clampCallVolume(150) = %d, want %d", got, maxCallVolPct)
	}
	if got := clampCallVolume(42); got != 42 {
		t.Fatalf("clampCallVolume(42) = %d, want 42", got)
	}
	raw := pcmFloat32ScaledToBytes([]float32{1.0}, earpiecePCMGain)
	bits := uint32(raw[0]) | uint32(raw[1])<<8 | uint32(raw[2])<<16 | uint32(raw[3])<<24
	gotSample := math.Float32frombits(bits)
	if math.Abs(float64(gotSample-earpiecePCMGain)) > 1e-5 {
		t.Fatalf("scaled sample = %f, want %f", gotSample, earpiecePCMGain)
	}
}

func TestPulseSourcePortForOutputPort(t *testing.T) {
	if got := pulseSourcePortForOutputPort("output-earpiece"); got != "input-builtin_mic" {
		t.Fatalf("earpiece source port = %q, want input-builtin_mic", got)
	}
	if got := pulseSourcePortForOutputPort("output-speaker"); got != "input-builtin_mic" {
		t.Fatalf("speaker source port = %q, want input-builtin_mic", got)
	}
	if got := pulseSourcePortForOutputPort("output-bluetooth_sco"); got != "input-bluetooth_sco_headset" {
		t.Fatalf("bt source port = %q, want input-bluetooth_sco_headset", got)
	}
}

func TestParseSourceOutputForPIDAndPrimaryInput(t *testing.T) {
	soSample := `Source Output #12
	Driver: protocol-native.c
	Owner Module: 15
	Client: 109
	Source: 4
	Corked: no
	Mute: no
	Properties:
		media.name = "FishWhatsApp Mic"
		application.process.id = "49053"
		policy.group = "call"
`
	idx, src, ok := parseSourceOutputForPID(soSample, 49053)
	if !ok || idx != "12" || src != "4" {
		t.Fatalf("got idx=%q src=%q ok=%v, want 12, 4, true", idx, src, ok)
	}
	if _, _, ok := parseSourceOutputForPID(soSample, 99999); ok {
		t.Fatalf("unexpected match for nonexistent pid")
	}

	sourcesSample := `0	sink.primary_output.monitor	module-droid-card.c	s24le 2ch 48000Hz	SUSPENDED
2	source.primary_input	module-droid-card.c	s16le 1ch 16000Hz	RUNNING
4	source.null	module-null-source.c	s16le 2ch 48000Hz	SUSPENDED
`
	if got := parsePrimaryInputSourceID(sourcesSample); got != "2" {
		t.Fatalf("primary input source ID = %q, want \"2\"", got)
	}
}

func TestParseSinkAndSourceActivePorts(t *testing.T) {
	sinksOut := `Sink #0
	State: RUNNING
	Name: sink.primary_output
	Description: Primary output
	Active Port: output-speaker

Sink #1
	State: SUSPENDED
	Name: sink.deep_buffer
	Active Port: output-earpiece
`
	if got := parseSinkActivePort(sinksOut, "sink.primary_output"); got != "output-speaker" {
		t.Fatalf("primary output active port = %q, want output-speaker", got)
	}
	if got := parseSinkActivePort(sinksOut, "sink.deep_buffer"); got != "output-earpiece" {
		t.Fatalf("deep_buffer active port = %q, want output-earpiece", got)
	}
	if got := parseSinkActivePort(sinksOut, "sink.missing"); got != "" {
		t.Fatalf("missing sink active port = %q, want empty", got)
	}

	sourcesOut := `Source #2
	State: RUNNING
	Name: source.primary_input
	Active Port: input-voice_call
`
	if got := parseSourceActivePort(sourcesOut, "source.primary_input"); got != "input-voice_call" {
		t.Fatalf("primary input active port = %q, want input-voice_call", got)
	}
}

func TestShouldTriggerRouteGuard(t *testing.T) {
	positives := []string{
		"Event 'change' on sink #0",
		"Event 'change' on source #2",
		"Event 'change' on card #1",
	}
	for _, line := range positives {
		if !shouldTriggerRouteGuard(line) {
			t.Fatalf("expected %q to trigger route guard", line)
		}
	}
	negatives := []string{
		"Event 'new' on client #42",
		"Event 'change' on sink-input #18",
		"Event 'remove' on source-output #7",
	}
	for _, line := range negatives {
		if shouldTriggerRouteGuard(line) {
			t.Fatalf("did not expect %q to trigger route guard", line)
		}
	}
}

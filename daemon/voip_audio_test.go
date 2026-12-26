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

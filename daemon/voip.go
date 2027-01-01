package main

// voip.go - Pure-Go WhatsApp VoIP call manager bridging meowcaller MLow/H.264 streams with Sailfish OS PulseAudio and GStreamer.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	whatsmeow "github.com/polymorfa/hypermeow"
	"github.com/polymorfa/hypermeow/types"
	"github.com/purpshell/meowcaller"
	"github.com/rs/zerolog"
)

// === Call Snapshot Models, Constants & Manager Initialization ===
// Defines call state snapshots, route-calibrated volume defaults, and initializes the meowcaller engine.
type CallParticipantInfo struct {
	JID        string `json:"jid"`
	Name       string `json:"name"`
	State      string `json:"state"`
	HandRaised bool   `json:"hand_raised"`
}

type CallSnapshot struct {
	Active                 bool                  `json:"active"`
	CallID                 string                `json:"call_id"`
	PeerJID                string                `json:"peer_jid"`
	PeerName               string                `json:"peer_name"`
	PeerPhone              string                `json:"peer_phone"`
	Direction              string                `json:"direction"` // incoming / outgoing
	Phase                  string                `json:"phase"`     // idle, calling, ringing, connecting, active, ended, waiting_room
	IsVideo                bool                  `json:"is_video"`
	SendingVideo           bool                  `json:"sending_video"`
	ReceivingVideo         bool                  `json:"receiving_video"`
	VideoUpgradePending    bool                  `json:"video_upgrade_pending"`
	RemoteVideoOrientation int                   `json:"remote_video_orientation"`
	RemoteVideoSeq         uint64                `json:"remote_video_seq"`
	Muted                  bool                  `json:"muted"`
	AudioRoute             string                `json:"audio_route"` // earpiece, speaker, bluetooth
	CallVolume             int                   `json:"call_volume"` // 15..100 (calibrated per route)
	IsGroup                bool                  `json:"is_group"`
	HandRaised             bool                  `json:"hand_raised"`
	Participants           []CallParticipantInfo `json:"participants"`
	LastReaction           string                `json:"last_reaction"`
	StartedAt              int64                 `json:"started_at"`
	AnsweredAt             int64                 `json:"answered_at"`
	DurationSec            int                   `json:"duration_sec"`
	Codec                  string                `json:"codec"`
	EndReason              string                `json:"end_reason"`
	HookError              string                `json:"hook_error"`
}

type VoIPManager struct {
	waMgr    *WAManager
	wa       *whatsmeow.Client
	mc       *meowcaller.Client
	store    *AppStore
	hub      *EventHub
	notifier *Notifier
	dataDir  string

	mu            sync.RWMutex
	currentCall   *meowcaller.Call
	snap          CallSnapshot
	audioStarted  bool
	videoStarted  bool
	audioCancel   context.CancelFunc
	micCmd        *exec.Cmd
	spkCmd        *exec.Cmd
	spkStdin      io.WriteCloser
	ringCmd       *exec.Cmd
	ringCancel    context.CancelFunc
	endToneCancel context.CancelFunc
	camCmd        *exec.Cmd
	decCmd        *exec.Cmd
	decStdin      io.WriteCloser
	remoteJPGPath string
	remoteJPGSeq  atomic.Uint64
	mutedFlag     atomic.Bool
	enabledFlag   atomic.Bool
	earpieceVol     atomic.Int32
	speakerVol      atomic.Int32
	routeMu         sync.Mutex
	lastPortForceNS atomic.Int64
}

const (
	defaultEarpieceVolPct = 42   // ~ -22.6 dB in PulseAudio cubic scale: natural handset loudness on smart-amp earpieces
	defaultSpeakerVolPct  = 78   // ~ -6.5 dB for hands-free loudspeaker
	minCallVolPct         = 15
	maxCallVolPct         = 100
	earpiecePCMGain       = 0.55 // -5.2 dB headroom on earpiece so loud remote speech never blasts or clips
)

func clampCallVolume(pct int) int {
	if pct < minCallVolPct {
		return minCallVolPct
	}
	if pct > maxCallVolPct {
		return maxCallVolPct
	}
	return pct
}

func loadIntSetting(store *AppStore, key string, fallback int) int {
	raw := strings.TrimSpace(store.GetSetting(key, ""))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return clampCallVolume(v)
}

func NewVoIPManager(waMgr *WAManager, store *AppStore, hub *EventHub, notifier *Notifier, dataDir string, logWriter io.Writer) *VoIPManager {
	if logWriter == nil {
		logWriter = os.Stderr
	}
	mcLogger := zerolog.New(zerolog.ConsoleWriter{
		Out:        logWriter,
		NoColor:    true,
		TimeFormat: "15:04:05.000",
	}).Level(zerolog.DebugLevel).With().Timestamp().Str("mod", "meowcaller").Logger()

	mc := meowcaller.NewClient(waMgr.cli, meowcaller.WithLogger(mcLogger))
	vm := &VoIPManager{
		waMgr:         waMgr,
		wa:            waMgr.cli,
		mc:            mc,
		store:         store,
		hub:           hub,
		notifier:      notifier,
		dataDir:       dataDir,
		remoteJPGPath: filepath.Join(dataDir, "tmp", "remote_video.jpg"),
		snap: CallSnapshot{
			Phase:        "idle",
			AudioRoute:   "earpiece",
			CallVolume:   defaultEarpieceVolPct,
			Codec:        "MLow 16kHz (Pure Go)",
			Participants: []CallParticipantInfo{},
		},
	}
	vm.earpieceVol.Store(int32(loadIntSetting(store, "voip_earpiece_vol", defaultEarpieceVolPct)))
	vm.speakerVol.Store(int32(loadIntSetting(store, "voip_speaker_vol", defaultSpeakerVolPct)))
	vm.snap.CallVolume = int(vm.earpieceVol.Load())
	vm.enabledFlag.Store(store.GetSetting("voip_enabled", "1") != "0")
	if err := mc.HookError(); err != nil {
		log.Printf("[voip] meowcaller hook warning: %v", err)
		vm.snap.HookError = err.Error()
	} else {
		log.Printf("[voip] meowcaller initialized (hook OK, enabled=%v)", vm.enabledFlag.Load())
	}

	mc.OnIncomingCall(vm.handleIncomingCall)
	return vm
}

// === Target Normalization, Settings & Lifecycle Controls ===
// Validates dial targets, toggles VoIP availability, shuts down media pipelines, and emits live snapshots.
func normalizeCallTarget(target string) (string, error) {
	t := strings.TrimSpace(target)
	if t == "" {
		return "", errors.New("nie podano numeru lub kontaktu")
	}
	if strings.ContainsRune(t, '@') {
		j, err := types.ParseJID(t)
		if err != nil {
			return "", fmt.Errorf("nieprawidłowy identyfikator: %w", err)
		}
		if j.Server == types.LegacyUserServer {
			j.Server = types.DefaultUserServer
		}
		return j.ToNonAD().String(), nil
	}
	digits := cleanPhoneDigits(t)
	if strings.HasPrefix(digits, "00") && len(digits) > 9 {
		digits = digits[2:]
	}
	if len(digits) < 7 {
		return "", errors.New("podaj pełny numer telefonu z kierunkowym kraju (np. +48600123456)")
	}
	return digits, nil
}

func (v *VoIPManager) IsEnabled() bool {
	return v.enabledFlag.Load()
}

func (v *VoIPManager) SetEnabled(enabled bool) {
	v.enabledFlag.Store(enabled)
	if enabled {
		_ = v.store.SetSetting("voip_enabled", "1")
	} else {
		_ = v.store.SetSetting("voip_enabled", "0")
	}
}

func (v *VoIPManager) Shutdown() {
	v.mu.Lock()
	c := v.currentCall
	v.mu.Unlock()
	if c != nil {
		_ = c.Hangup()
	}
	v.mu.Lock()
	v.stopMediaLocked()
	v.stopEndToneLocked()
	v.mu.Unlock()
	v.restoreDefaultAudioProfile()
}

func (v *VoIPManager) Snapshot() CallSnapshot {
	v.mu.RLock()
	s := v.snap
	v.mu.RUnlock()
	if s.Active && s.AnsweredAt > 0 && s.Phase == "active" {
		s.DurationSec = int(time.Since(time.Unix(s.AnsweredAt, 0)).Seconds())
	}
	s.RemoteVideoSeq = v.remoteJPGSeq.Load()
	return s
}

func (v *VoIPManager) emit() {
	v.hub.Publish("call", v.Snapshot())
}

func phaseToString(p meowcaller.CallPhase) string {
	switch p {
	case meowcaller.CallPhaseIdle:
		return "idle"
	case meowcaller.CallPhaseCalling:
		return "calling"
	case meowcaller.CallPhaseRinging:
		return "ringing"
	case meowcaller.CallPhaseConnecting:
		return "connecting"
	case meowcaller.CallPhaseActive:
		return "active"
	case meowcaller.CallPhaseEnded:
		return "ended"
	case meowcaller.CallPhaseWaitingRoom:
		return "waiting_room"
	default:
		return "idle"
	}
}

func (v *VoIPManager) resolvePeerInfo(jid string) (string, string) {
	if v.waMgr != nil {
		name := v.waMgr.resolveNameWithLID(jid)
		phone := v.waMgr.resolvePhoneForJID(jid)
		return name, phone
	}
	return v.store.ResolveDisplayName(jid), ""
}

// === Incoming & Outgoing Call Setup ===
// Handles incoming WhatsApp call offers and initiates 1:1 or group audio/video calls with ringback cues.
func (v *VoIPManager) handleIncomingCall(call *meowcaller.Call) {
	peerJID := call.Peer().ToNonAD().String()
	peerName, peerPhone := v.resolvePeerInfo(peerJID)
	now := time.Now().Unix()

	if !v.enabledFlag.Load() {
		log.Printf("[voip] incoming call from %s (%s) ignored (VoIP disabled in settings)", peerName, peerJID)
		_ = v.store.UpsertCallLog(CallLog{
			ID:        call.ID(),
			PeerJID:   peerJID,
			PeerName:  peerName,
			PeerPhone: peerPhone,
			Direction: "incoming",
			IsVideo:   call.IsVideo(),
			Status:    "missed",
			StartedAt: now,
		})
		v.notifier.NotifyMessage(peerJID, peerName, "📞 Przychodzące połączenie (VoIP wyłączone w Ustawieniach)")
		v.hub.Publish("call_log_updated", map[string]any{"id": call.ID()})
		return
	}

	log.Printf("[voip] incoming call %s from %s (%s / %s) video=%v", call.ID(), peerName, peerPhone, peerJID, call.IsVideo())

	v.mu.Lock()
	if v.currentCall != nil {
		v.mu.Unlock()
		log.Printf("[voip] rejecting incoming call %s: another call already active", call.ID())
		_ = call.Reject()
		return
	}
	v.stopEndToneLocked()
	v.currentCall = call
	v.audioStarted = false
	v.videoStarted = false
	v.mutedFlag.Store(false)
	route := "earpiece"
	if call.IsVideo() {
		route = "speaker"
	}
	_, isGroup := call.GroupState()
	v.snap = CallSnapshot{
		Active:       true,
		CallID:       call.ID(),
		PeerJID:      peerJID,
		PeerName:     peerName,
		PeerPhone:    peerPhone,
		Direction:    "incoming",
		Phase:        "ringing",
		IsVideo:      call.IsVideo(),
		AudioRoute:   route,
		CallVolume:   v.volumeForRoute(route),
		IsGroup:      isGroup,
		StartedAt:    now,
		Codec:        "MLow 16kHz (Pure Go)",
		Participants: []CallParticipantInfo{},
	}
	v.mu.Unlock()

	_ = v.store.UpsertCallLog(CallLog{
		ID:        call.ID(),
		PeerJID:   peerJID,
		PeerName:  peerName,
		PeerPhone: peerPhone,
		Direction: "incoming",
		IsVideo:   call.IsVideo(),
		IsGroup:   isGroup,
		Status:    "ringing",
		StartedAt: now,
	})

	v.attachCallCallbacks(call)
	v.notifier.NotifyIncomingCall(peerName, call.IsVideo())
	v.emit()
}

func (v *VoIPManager) StartCall(ctx context.Context, target string, video bool) (CallSnapshot, error) {
	if !v.enabledFlag.Load() {
		return v.Snapshot(), errors.New("połączenia VoIP są wyłączone w Ustawieniach")
	}
	if v.wa == nil || !v.wa.IsConnected() {
		return v.Snapshot(), errors.New("brak połączenia z WhatsApp")
	}
	if err := v.mc.HookError(); err != nil {
		return v.Snapshot(), fmt.Errorf("silnik VoIP niedostępny: %w", err)
	}
	normTarget, err := normalizeCallTarget(target)
	if err != nil {
		return v.Snapshot(), err
	}

	v.mu.Lock()
	if v.currentCall != nil {
		v.mu.Unlock()
		return v.Snapshot(), errors.New("trwa już aktywne połączenie")
	}
	v.mu.Unlock()

	log.Printf("[voip] StartCall target=%q normalized=%q video=%v", target, normTarget, video)
	callCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	call, err := v.mc.CallWithOptions(callCtx, normTarget, meowcaller.CallOptions{Video: video})
	if err != nil {
		log.Printf("[voip] StartCall(%q) failed: %v", normTarget, err)
		return v.Snapshot(), err
	}

	peerJID := call.Peer().ToNonAD().String()
	if peerJID == "" {
		if j, err := parseTargetJID(normTarget); err == nil {
			peerJID = j.ToNonAD().String()
		}
	}
	peerName, peerPhone := v.resolvePeerInfo(peerJID)
	now := time.Now().Unix()
	route := "earpiece"
	if video {
		route = "speaker"
	}

	v.mu.Lock()
	v.stopEndToneLocked()
	v.currentCall = call
	v.audioStarted = false
	v.videoStarted = false
	v.mutedFlag.Store(false)
	v.snap = CallSnapshot{
		Active:       true,
		CallID:       call.ID(),
		PeerJID:      peerJID,
		PeerName:     peerName,
		PeerPhone:    peerPhone,
		Direction:    "outgoing",
		Phase:        phaseToString(call.State()),
		IsVideo:      video,
		AudioRoute:   route,
		CallVolume:   v.volumeForRoute(route),
		IsGroup:      false,
		StartedAt:    now,
		Codec:        "MLow 16kHz (Pure Go)",
		Participants: []CallParticipantInfo{},
	}
	v.mu.Unlock()

	_ = v.store.UpsertCallLog(CallLog{
		ID:        call.ID(),
		PeerJID:   peerJID,
		PeerName:  peerName,
		PeerPhone: peerPhone,
		Direction: "outgoing",
		IsVideo:   video,
		IsGroup:   false,
		Status:    "calling",
		StartedAt: now,
	})

	log.Printf("[voip] outgoing call %s created for %s (%s / %s), phase=%s", call.ID(), peerName, peerPhone, peerJID, phaseToString(call.State()))
	v.attachCallCallbacks(call)
	v.reconcilePostAttach(call)
	if st := call.State(); st != meowcaller.CallPhaseActive && st != meowcaller.CallPhaseEnded {
		v.startRingback(call, route)
	}
	v.emit()
	return v.Snapshot(), nil
}

func (v *VoIPManager) StartGroupCall(ctx context.Context, groupJID string, targets []string, video bool) (CallSnapshot, error) {
	if !v.enabledFlag.Load() {
		return v.Snapshot(), errors.New("połączenia VoIP są wyłączone w Ustawieniach")
	}
	if v.wa == nil || !v.wa.IsConnected() {
		return v.Snapshot(), errors.New("brak połączenia z WhatsApp")
	}
	if err := v.mc.HookError(); err != nil {
		return v.Snapshot(), fmt.Errorf("silnik VoIP niedostępny: %w", err)
	}
	v.mu.Lock()
	if v.currentCall != nil {
		v.mu.Unlock()
		return v.Snapshot(), errors.New("trwa już aktywne połączenie")
	}
	v.mu.Unlock()

	log.Printf("[voip] StartGroupCall group=%q targets=%d video=%v", groupJID, len(targets), video)
	callCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	var call *meowcaller.Call
	var err error
	if groupJID != "" {
		call, err = v.mc.GroupCallByIDWithOptions(callCtx, groupJID, meowcaller.GroupCallOptions{
			GroupJID: groupJID,
			Video:    video,
		})
	} else {
		normTargets := make([]string, 0, len(targets))
		for _, t := range targets {
			if nt, nerr := normalizeCallTarget(t); nerr == nil {
				normTargets = append(normTargets, nt)
			}
		}
		call, err = v.mc.GroupCallWithOptions(callCtx, normTargets, meowcaller.GroupCallOptions{Video: video})
	}
	if err != nil {
		log.Printf("[voip] StartGroupCall failed: %v", err)
		return v.Snapshot(), err
	}

	peerJID := groupJID
	if peerJID == "" && len(targets) > 0 {
		peerJID = targets[0]
	}
	peerName, peerPhone := v.resolvePeerInfo(peerJID)
	now := time.Now().Unix()

	v.mu.Lock()
	v.stopEndToneLocked()
	v.currentCall = call
	v.audioStarted = false
	v.videoStarted = false
	v.mutedFlag.Store(false)
	v.snap = CallSnapshot{
		Active:       true,
		CallID:       call.ID(),
		PeerJID:      peerJID,
		PeerName:     peerName,
		PeerPhone:    peerPhone,
		Direction:    "outgoing",
		Phase:        phaseToString(call.State()),
		IsVideo:      video,
		AudioRoute:   "speaker",
		CallVolume:   v.volumeForRoute("speaker"),
		IsGroup:      true,
		StartedAt:    now,
		Codec:        "MLow 16kHz (Pure Go)",
		Participants: []CallParticipantInfo{},
	}
	v.mu.Unlock()

	_ = v.store.UpsertCallLog(CallLog{
		ID:        call.ID(),
		PeerJID:   peerJID,
		PeerName:  peerName,
		PeerPhone: peerPhone,
		Direction: "outgoing",
		IsVideo:   video,
		IsGroup:   true,
		Status:    "calling",
		StartedAt: now,
	})

	v.attachCallCallbacks(call)
	v.reconcilePostAttach(call)
	if st := call.State(); st != meowcaller.CallPhaseActive && st != meowcaller.CallPhaseEnded {
		v.startRingback(call, "speaker")
	}
	v.emit()
	return v.Snapshot(), nil
}

// === Call Event Callbacks & Teardown ===
// Attaches meowcaller phase, media-ready, video, group, reaction, and end callbacks and logs completed calls.
func (v *VoIPManager) reconcilePostAttach(call *meowcaller.Call) {
	st := call.State()
	if st == meowcaller.CallPhaseEnded {
		v.finalizeCall(call, "ended_early")
		return
	}
	v.mu.Lock()
	if v.currentCall == call {
		v.snap.Phase = phaseToString(st)
	}
	v.mu.Unlock()
}

func (v *VoIPManager) attachCallCallbacks(call *meowcaller.Call) {
	call.OnStateChange(func(phase meowcaller.CallPhase) {
		pStr := phaseToString(phase)
		log.Printf("[voip] call %s phase -> %s", call.ID(), pStr)
		v.mu.Lock()
		if v.currentCall != call {
			v.mu.Unlock()
			return
		}
		v.snap.Phase = pStr
		if phase == meowcaller.CallPhaseActive && v.snap.AnsweredAt == 0 {
			v.snap.AnsweredAt = time.Now().Unix()
		}
		v.mu.Unlock()
		v.emit()
	})

	call.OnPeerAccept(func() {
		log.Printf("[voip] call %s peer accepted", call.ID())
		v.notifier.ClearIncomingCall()
		v.mu.Lock()
		if v.currentCall != call {
			v.mu.Unlock()
			return
		}
		if v.snap.AnsweredAt == 0 {
			v.snap.AnsweredAt = time.Now().Unix()
		}
		route := v.snap.AudioRoute
		v.mu.Unlock()
		// Start audio bridge early so the very first inbound RTP frames are never lost
		v.startAudioBridge(call, route)
		v.emit()
	})

	call.OnReady(func() {
		log.Printf("[voip] call %s media ready!", call.ID())
		v.notifier.ClearIncomingCall()
		v.mu.Lock()
		if v.currentCall != call {
			v.mu.Unlock()
			return
		}
		if v.snap.AnsweredAt == 0 {
			v.snap.AnsweredAt = time.Now().Unix()
		}
		v.snap.Phase = "active"
		isVideo := v.snap.IsVideo
		route := v.snap.AudioRoute
		v.mu.Unlock()

		v.startAudioBridge(call, route)
		if isVideo {
			v.startVideoBridge(call, true)
		} else {
			v.startVideoReceiverOnly(call)
		}
		v.emit()
	})

	call.OnVideoState(func(vs meowcaller.VideoState) {
		log.Printf("[voip] video state: active=%v upgrade=%v orient=%d", vs.Active, vs.Upgrade, vs.Orientation)
		v.mu.Lock()
		if v.currentCall != call {
			v.mu.Unlock()
			return
		}
		v.snap.ReceivingVideo = vs.Active
		v.snap.VideoUpgradePending = vs.Upgrade
		v.snap.RemoteVideoOrientation = vs.Orientation
		if vs.Active {
			v.snap.IsVideo = true
		}
		v.mu.Unlock()
		if vs.Active {
			v.startVideoReceiverOnly(call)
		}
		v.emit()
	})

	call.OnGroupState(func(gs meowcaller.GroupCallState) {
		parts := make([]CallParticipantInfo, 0, len(gs.Participants))
		for _, p := range gs.Participants {
			pj := p.JID.ToNonAD().String()
			pName, _ := v.resolvePeerInfo(pj)
			parts = append(parts, CallParticipantInfo{
				JID:        pj,
				Name:       pName,
				State:      p.State,
				HandRaised: p.HandRaised,
			})
		}
		v.mu.Lock()
		if v.currentCall == call {
			v.snap.IsGroup = true
			v.snap.Participants = parts
		}
		v.mu.Unlock()
		v.emit()
	})

	call.OnReaction(func(rx meowcaller.CallReaction) {
		v.mu.Lock()
		if v.currentCall == call {
			if rx.Removed {
				v.snap.LastReaction = ""
			} else {
				v.snap.LastReaction = rx.Emoji
			}
		}
		v.mu.Unlock()
		v.emit()
	})

	call.OnEnd(func(reason string) {
		v.finalizeCall(call, reason)
	})
}

func (v *VoIPManager) finalizeCall(call *meowcaller.Call, reason string) {
	log.Printf("[voip] call %s ended: %s", call.ID(), reason)
	v.notifier.ClearIncomingCall()

	v.mu.Lock()
	if v.currentCall != call {
		v.mu.Unlock()
		return
	}
	now := time.Now().Unix()
	dur := 0
	status := "missed"
	if v.snap.AnsweredAt > 0 {
		dur = int(now - v.snap.AnsweredAt)
		if dur < 0 {
			dur = 0
		}
		status = "answered"
	} else if v.snap.Direction == "outgoing" {
		status = "unanswered"
	} else if strings.Contains(strings.ToLower(reason), "reject") {
		status = "rejected"
	}

	cl := CallLog{
		ID:          v.snap.CallID,
		PeerJID:     v.snap.PeerJID,
		PeerName:    v.snap.PeerName,
		PeerPhone:   v.snap.PeerPhone,
		Direction:   v.snap.Direction,
		IsVideo:     v.snap.IsVideo,
		IsGroup:     v.snap.IsGroup,
		Status:      status,
		StartedAt:   v.snap.StartedAt,
		AnsweredAt:  v.snap.AnsweredAt,
		EndedAt:     now,
		DurationSec: dur,
	}
	wasAnswered := v.snap.AnsweredAt > 0
	prevRoute := v.snap.AudioRoute
	prevDirection := v.snap.Direction

	v.snap.Active = false
	v.snap.Phase = "ended"
	v.snap.EndReason = reason
	v.snap.DurationSec = dur
	v.currentCall = nil
	v.stopMediaLocked()
	v.mu.Unlock()

	_ = v.store.UpsertCallLog(cl)
	if strings.EqualFold(reason, "hangup") || strings.EqualFold(reason, "rejected") && prevDirection == "incoming" {
		v.restoreDefaultAudioProfile()
	} else {
		go v.playEndTone(prevRoute, reason, wasAnswered)
	}
	v.emit()
	v.hub.Publish("call_log_updated", cl)
}

// === Interactive In-Call Controls ===
// Answers, rejects, hangs up, toggles mute/volume/route/camera, and sends reactions or group actions.
func (v *VoIPManager) Answer() error {
	v.mu.RLock()
	call := v.currentCall
	route := v.snap.AudioRoute
	v.mu.RUnlock()
	if call == nil {
		return errors.New("brak połączenia do odebrania")
	}
	log.Printf("[voip] answering call %s", call.ID())
	v.notifier.ClearIncomingCall()
	// Pre-attach audio bridge before answering so inbound RTP has a live sink immediately
	v.startAudioBridge(call, route)
	if err := call.Answer(); err != nil {
		log.Printf("[voip] answer call %s failed: %v", call.ID(), err)
		return err
	}
	return nil
}

func (v *VoIPManager) Reject() error {
	v.mu.RLock()
	call := v.currentCall
	v.mu.RUnlock()
	if call == nil {
		return nil
	}
	log.Printf("[voip] rejecting call %s", call.ID())
	v.notifier.ClearIncomingCall()
	err := call.Reject()
	if err != nil {
		log.Printf("[voip] reject call %s error: %v (cleaning up locally)", call.ID(), err)
		v.finalizeCall(call, "rejected")
	}
	return err
}

func (v *VoIPManager) Hangup() error {
	v.mu.RLock()
	call := v.currentCall
	v.mu.RUnlock()
	if call == nil {
		return nil
	}
	log.Printf("[voip] hanging up call %s", call.ID())
	v.notifier.ClearIncomingCall()
	err := call.Hangup()
	if err != nil {
		log.Printf("[voip] hangup call %s error: %v (cleaning up locally)", call.ID(), err)
		v.finalizeCall(call, "hangup")
	}
	return err
}

func (v *VoIPManager) SetMuted(muted bool) error {
	v.mutedFlag.Store(muted)
	v.mu.Lock()
	call := v.currentCall
	v.snap.Muted = muted
	v.mu.Unlock()
	if call != nil {
		_ = call.SetMuted(muted)
	}
	v.emit()
	return nil
}

func pulsePortForRoute(route string) string {
	switch route {
	case "speaker":
		return "output-speaker"
	case "bluetooth":
		return "output-bluetooth_sco"
	default:
		return "output-earpiece"
	}
}

func (v *VoIPManager) volumeForRoute(route string) int {
	if route == "speaker" {
		return clampCallVolume(int(v.speakerVol.Load()))
	}
	return clampCallVolume(int(v.earpieceVol.Load()))
}

func (v *VoIPManager) currentCallVolume() int {
	v.mu.RLock()
	route := v.snap.AudioRoute
	v.mu.RUnlock()
	return v.volumeForRoute(route)
}

func (v *VoIPManager) pcmGainForCurrentRoute() float32 {
	v.mu.RLock()
	route := v.snap.AudioRoute
	v.mu.RUnlock()
	if route == "speaker" {
		return 1.0
	}
	return earpiecePCMGain
}

func (v *VoIPManager) SetCallVolume(pct int) error {
	vol := clampCallVolume(pct)
	v.mu.Lock()
	route := v.snap.AudioRoute
	v.snap.CallVolume = vol
	var pids []int
	if v.spkCmd != nil && v.spkCmd.Process != nil {
		pids = append(pids, v.spkCmd.Process.Pid)
	}
	if v.ringCmd != nil && v.ringCmd.Process != nil {
		pids = append(pids, v.ringCmd.Process.Pid)
	}
	v.mu.Unlock()

	if route == "speaker" {
		v.speakerVol.Store(int32(vol))
		_ = v.store.SetSetting("voip_speaker_vol", strconv.Itoa(vol))
	} else {
		v.earpieceVol.Store(int32(vol))
		_ = v.store.SetSetting("voip_earpiece_vol", strconv.Itoa(vol))
	}
	for _, pid := range pids {
		v.applyPIDVolume(pid, vol)
	}
	v.emit()
	return nil
}

func (v *VoIPManager) SetAudioRoute(route string) error {
	switch route {
	case "speaker", "bluetooth":
	default:
		route = "earpiece"
	}
	port := pulsePortForRoute(route)
	vol := v.volumeForRoute(route)

	v.mu.Lock()
	v.snap.AudioRoute = route
	v.snap.CallVolume = vol
	hasCall := v.currentCall != nil
	var pids []int
	if v.spkCmd != nil && v.spkCmd.Process != nil {
		pids = append(pids, v.spkCmd.Process.Pid)
	}
	if v.ringCmd != nil && v.ringCmd.Process != nil {
		pids = append(pids, v.ringCmd.Process.Pid)
	}
	v.mu.Unlock()

	v.routeMu.Lock()
	if hasCall {
		v.enterVoiceCallAudioProfile(port)
	}
	for _, pid := range pids {
		v.movePIDToPrimaryOutput(pid, vol)
	}
	v.setPulsePortForced(port)
	v.routeMu.Unlock()
	v.emit()
	return nil
}

func (v *VoIPManager) SetVideoEnabled(enabled bool) error {
	v.mu.Lock()
	call := v.currentCall
	v.mu.Unlock()
	if call == nil {
		return errors.New("brak aktywnego połączenia")
	}
	if enabled {
		if err := call.StartVideo(); err != nil {
			_ = call.SetVideoEnabled(true)
		}
		v.startVideoBridge(call, true)
		_ = v.SetAudioRoute("speaker")
	} else {
		_ = call.StopVideo()
		v.mu.Lock()
		v.stopCameraLocked()
		v.snap.SendingVideo = false
		v.mu.Unlock()
	}
	v.emit()
	return nil
}

func (v *VoIPManager) AcceptVideoUpgrade() error {
	v.mu.Lock()
	call := v.currentCall
	v.snap.VideoUpgradePending = false
	v.snap.IsVideo = true
	v.mu.Unlock()
	if call == nil {
		return errors.New("brak aktywnego połączenia")
	}
	if err := call.AcceptVideo(); err != nil {
		return err
	}
	v.startVideoBridge(call, true)
	_ = v.SetAudioRoute("speaker")
	v.emit()
	return nil
}

func (v *VoIPManager) SendReaction(emoji string) error {
	v.mu.RLock()
	call := v.currentCall
	v.mu.RUnlock()
	if call == nil {
		return errors.New("brak aktywnego połączenia")
	}
	return call.SendReaction(emoji)
}

func (v *VoIPManager) SetHandRaised(raised bool) error {
	v.mu.Lock()
	call := v.currentCall
	v.snap.HandRaised = raised
	v.mu.Unlock()
	if call == nil {
		return errors.New("brak aktywnego połączenia")
	}
	err := call.SetHandRaised(raised)
	v.emit()
	return err
}

func (v *VoIPManager) AddParticipant(ctx context.Context, target string) error {
	v.mu.RLock()
	call := v.currentCall
	v.mu.RUnlock()
	if call == nil {
		return errors.New("brak aktywnego połączenia")
	}
	norm, err := normalizeCallTarget(target)
	if err != nil {
		return err
	}
	return call.AddParticipant(ctx, norm)
}

// === Sailfish OS PulseAudio Routing & Stream Pinning ===
// Drives droid-hal sink/source port bounces and pins pacat streams to primary audio endpoints with calibrated volume.
func pactlCommand(args ...string) *exec.Cmd {
	cmd := exec.Command("pactl", args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	return cmd
}

func (v *VoIPManager) setPulseCardProfile(profile string) {
	if _, err := exec.LookPath("pactl"); err != nil {
		return
	}
	cmd := pactlCommand("set-card-profile", "droid_card.primary", profile)
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Printf("[voip] pactl set-card-profile %s failed: %v (%s)", profile, err, strings.TrimSpace(string(out)))
	}
}

func (v *VoIPManager) setPulsePort(port string) {
	if _, err := exec.LookPath("pactl"); err != nil {
		return
	}
	cmd := pactlCommand("set-sink-port", "sink.primary_output", port)
	if out, err := cmd.CombinedOutput(); err != nil {
		log.Printf("[voip] pactl set-sink-port %s failed: %v (%s)", port, err, strings.TrimSpace(string(out)))
	}
}

// setPulsePortForced bounces sink.primary_output through output-parking before setting port.
// On Sailfish OS droid-hal devices (e.g. Fairphone 5 dual Awinic smart amps), sink.deep_buffer
// can switch the hardware amplifier mixer into stereo "Music" speaker mode without updating
// sink.primary_output's cached port name; bouncing through output-parking guarantees PulseAudio
// calls droid-hal set_port() so the top amplifier actually loads the quiet "Receiver" profile
// and powers off the bottom loudspeaker.
func (v *VoIPManager) setPulsePortForced(port string) {
	if _, err := exec.LookPath("pactl"); err != nil {
		return
	}
	v.lastPortForceNS.Store(time.Now().UnixNano())
	if port != "output-parking" {
		_ = pactlCommand("set-sink-port", "sink.primary_output", "output-parking").Run()
	}
	v.setPulsePort(port)
	v.lastPortForceNS.Store(time.Now().UnixNano())
}

func (v *VoIPManager) setPulseSourcePort(port string) {
	if _, err := exec.LookPath("pactl"); err != nil {
		return
	}
	if out, err := pactlCommand("set-source-port", "source.primary_input", port).CombinedOutput(); err != nil {
		log.Printf("[voip] pactl set-source-port %s failed: %v (%s)", port, err, strings.TrimSpace(string(out)))
	}
	_ = pactlCommand("set-source-mute", "source.primary_input", "0").Run()
	_ = pactlCommand("set-source-volume", "source.primary_input", "100%").Run()
}

// setPulseSourcePortForced bounces source.primary_input through input-parking before selecting
// the active microphone port. This clears any stale cellular modem tap (input-voice_call) left
// over from a previous GSM call and guarantees droid-hal opens the real hardware microphone.
func (v *VoIPManager) setPulseSourcePortForced(port string) {
	if _, err := exec.LookPath("pactl"); err != nil {
		return
	}
	if port != "input-parking" {
		_ = pactlCommand("set-source-port", "source.primary_input", "input-parking").Run()
	}
	v.setPulseSourcePort(port)
}

func pulseSourcePortForOutputPort(outPort string) string {
	if outPort == "output-bluetooth_sco" {
		return "input-bluetooth_sco_headset"
	}
	return "input-builtin_mic"
}

// enterVoiceCallAudioProfile prepares droid_card.primary for VoIP audio on Sailfish OS.
// IMPORTANT (verified on Fairphone 5 / Qualcomm QCM6490 droid-hal):
//   - Card profile "voicecall" (AUDIO_MODE_IN_CALL) is reserved for cellular modem calls: without
//     an active GSM/VoLTE modem session, source.primary_input yields 100% zero PCM (peak=0.0000)
//     at ~7.2 kB/s instead of live 16 kHz mic audio.
//   - Card profile "communication" (AUDIO_MODE_IN_COMMUNICATION) gates/mutes input-builtin_mic
//     on Fairphone 5 (especially in speaker mode where capture drops to 0/6400 non-zero samples).
//   - Card profile "default" paired with output-parking -> output-earpiece bounce still loads the
//     hardware Awinic "Receiver" profile on the top speaker (disabling the bottom loudspeaker)
//     while delivering continuous, full-rate 16 kHz microphone audio in both earpiece and speaker modes.
func (v *VoIPManager) enterVoiceCallAudioProfile(port string) {
	v.setPulseCardProfile("default")
	if port == "" {
		port = v.currentPulsePort()
	}
	v.setPulsePortForced(port)
	v.setPulseSourcePortForced(pulseSourcePortForOutputPort(port))
}

func (v *VoIPManager) restoreDefaultAudioProfile() {
	v.setPulseCardProfile("default")
	v.setPulsePort("output-speaker")
}

func (v *VoIPManager) currentPulsePort() string {
	v.mu.RLock()
	route := v.snap.AudioRoute
	v.mu.RUnlock()
	return pulsePortForRoute(route)
}

// parseSinkInputForPID parses `LC_ALL=C pactl list sink-inputs` output and returns the
// sink-input index and its current sink index for a given pacat process PID.
func parseSinkInputForPID(output string, pid int) (sinkInputID string, sinkID string, found bool) {
	wantPID := fmt.Sprintf(`application.process.id = "%d"`, pid)
	var curID, curSink string
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "Sink Input #") {
			curID = strings.TrimPrefix(line, "Sink Input #")
			curSink = ""
			continue
		}
		if curID == "" {
			continue
		}
		if strings.HasPrefix(line, "Sink: ") {
			curSink = strings.TrimSpace(strings.TrimPrefix(line, "Sink: "))
			continue
		}
		if line == wantPID {
			return curID, curSink, true
		}
	}
	return "", "", false
}

// parseSinkActivePort parses `LC_ALL=C pactl list sinks` and returns the Active Port
// for the named sink (e.g. "sink.primary_output").
func parseSinkActivePort(output, sinkName string) string {
	inTarget := false
	wantName := "Name: " + sinkName
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "Sink #") {
			inTarget = false
			continue
		}
		if line == wantName {
			inTarget = true
			continue
		}
		if inTarget && strings.HasPrefix(line, "Active Port: ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "Active Port: "))
		}
	}
	return ""
}

// parseSourceActivePort parses `LC_ALL=C pactl list sources` and returns the Active Port
// for the named source (e.g. "source.primary_input").
func parseSourceActivePort(output, sourceName string) string {
	inTarget := false
	wantName := "Name: " + sourceName
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "Source #") {
			inTarget = false
			continue
		}
		if line == wantName {
			inTarget = true
			continue
		}
		if inTarget && strings.HasPrefix(line, "Active Port: ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "Active Port: "))
		}
	}
	return ""
}

// shouldTriggerRouteGuard filters `LC_ALL=C pactl subscribe` lines to only audio-route
// relevant PulseAudio sink/source/card change events (ignoring noisy client/meter updates).
func shouldTriggerRouteGuard(line string) bool {
	return strings.Contains(line, "'change' on sink #") ||
		strings.Contains(line, "'change' on source #") ||
		strings.Contains(line, "'change' on card #")
}

func (v *VoIPManager) activePrimaryOutputPort() string {
	if _, err := exec.LookPath("pactl"); err != nil {
		return ""
	}
	out, err := pactlCommand("list", "sinks").Output()
	if err != nil {
		return ""
	}
	return parseSinkActivePort(string(out), "sink.primary_output")
}

func (v *VoIPManager) activePrimaryInputPort() string {
	if _, err := exec.LookPath("pactl"); err != nil {
		return ""
	}
	out, err := pactlCommand("list", "sources").Output()
	if err != nil {
		return ""
	}
	return parseSourceActivePort(string(out), "source.primary_input")
}

// ensureActiveCallRoute verifies that Sailfish OHM / module-policy-enforcement (e.g. `ihf`
// delayed_port_change from player audio focus, ringtone teardown, or system notifications)
// has not flipped sink.primary_output back to output-speaker while a call is in earpiece mode.
func (v *VoIPManager) ensureActiveCallRoute(checkSink, checkSource bool) {
	v.routeMu.Lock()
	defer v.routeMu.Unlock()

	v.mu.RLock()
	active := v.currentCall != nil
	route := v.snap.AudioRoute
	var pids []int
	if v.spkCmd != nil && v.spkCmd.Process != nil {
		pids = append(pids, v.spkCmd.Process.Pid)
	}
	if v.ringCmd != nil && v.ringCmd.Process != nil {
		pids = append(pids, v.ringCmd.Process.Pid)
	}
	v.mu.RUnlock()

	if !active {
		return
	}
	wantPort := pulsePortForRoute(route)
	vol := v.volumeForRoute(route)

	if checkSink {
		if actualOut := v.activePrimaryOutputPort(); actualOut != "" && actualOut != wantPort {
			log.Printf("[voip] route guard: sink.primary_output drifted to %s (want %s); restoring", actualOut, wantPort)
			v.setPulsePortForced(wantPort)
			for _, pid := range pids {
				v.movePIDToPrimaryOutput(pid, vol)
			}
		}
	}

	if checkSource {
		if actualIn := v.activePrimaryInputPort(); actualIn == "input-voice_call" {
			wantIn := pulseSourcePortForOutputPort(wantPort)
			log.Printf("[voip] route guard: source.primary_input drifted to %s; restoring %s", actualIn, wantIn)
			v.setPulseSourcePortForced(wantIn)
		}
	}
}

// watchAudioRoute listens to event-driven `pactl subscribe` notifications ONLY while a call
// or ringback context is active, restoring the desired earpiece/speaker port within ~80ms
// whenever Sailfish OHM or module-policy-enforcement overrides sink.primary_output.
func (v *VoIPManager) watchAudioRoute(ctx context.Context) {
	if _, err := exec.LookPath("pactl"); err != nil {
		return
	}
	cmd := exec.CommandContext(ctx, "pactl", "subscribe")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err := cmd.Start(); err != nil {
		return
	}

	var pendingMask atomic.Uint32 // bit 1 = sink, bit 2 = source
	triggerCh := make(chan struct{}, 1)
	go func() {
		var timer *time.Timer
		var timerC <-chan time.Time
		defer func() {
			if timer != nil {
				timer.Stop()
			}
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case <-triggerCh:
				if timer == nil {
					timer = time.NewTimer(80 * time.Millisecond)
				} else {
					if !timer.Stop() {
						select {
						case <-timer.C:
						default:
						}
					}
					timer.Reset(80 * time.Millisecond)
				}
				timerC = timer.C
			case <-timerC:
				timerC = nil
				if ctx.Err() != nil {
					return
				}
				mask := pendingMask.Swap(0)
				v.ensureActiveCallRoute(mask&1 != 0, mask&2 != 0)
			}
		}
	}()

	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		line := sc.Text()
		if !shouldTriggerRouteGuard(line) {
			continue
		}
		// Ignore PulseAudio events triggered by our own output-parking -> target port bounce
		lastNS := v.lastPortForceNS.Load()
		if lastNS > 0 && time.Since(time.Unix(0, lastNS)) < 250*time.Millisecond {
			continue
		}
		var bits uint32
		if strings.Contains(line, "'change' on sink #") {
			bits |= 1
		}
		if strings.Contains(line, "'change' on source #") {
			bits |= 2
		}
		if strings.Contains(line, "'change' on card #") {
			bits |= 3
		}
		pendingMask.Or(bits)
		select {
		case triggerCh <- struct{}{}:
		default:
		}
	}
	_ = cmd.Wait()
}

// parsePrimaryOutputSinkID parses `LC_ALL=C pactl list short sinks` and returns the numeric
// index of `sink.primary_output` if present.
func parsePrimaryOutputSinkID(output string) string {
	for _, rawLine := range strings.Split(output, "\n") {
		fields := strings.Fields(rawLine)
		if len(fields) >= 2 && fields[1] == "sink.primary_output" {
			return fields[0]
		}
	}
	return ""
}

// parseSourceOutputForPID parses `LC_ALL=C pactl list source-outputs` output and returns the
// source-output index and its current source index for a given pacat/parec process PID.
func parseSourceOutputForPID(output string, pid int) (sourceOutputID string, sourceID string, found bool) {
	wantPID := fmt.Sprintf(`application.process.id = "%d"`, pid)
	var curID, curSource string
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if strings.HasPrefix(line, "Source Output #") {
			curID = strings.TrimPrefix(line, "Source Output #")
			curSource = ""
			continue
		}
		if curID == "" {
			continue
		}
		if strings.HasPrefix(line, "Source: ") {
			curSource = strings.TrimSpace(strings.TrimPrefix(line, "Source: "))
			continue
		}
		if line == wantPID {
			return curID, curSource, true
		}
	}
	return "", "", false
}

// parsePrimaryInputSourceID parses `LC_ALL=C pactl list short sources` and returns the numeric
// index of `source.primary_input` if present.
func parsePrimaryInputSourceID(output string) string {
	for _, rawLine := range strings.Split(output, "\n") {
		fields := strings.Fields(rawLine)
		if len(fields) >= 2 && fields[1] == "source.primary_input" {
			return fields[0]
		}
	}
	return ""
}

func (v *VoIPManager) movePIDToPrimaryInput(pid int) (bool, bool) {
	if pid <= 0 {
		return false, false
	}
	if _, err := exec.LookPath("pactl"); err != nil {
		return false, false
	}
	out, err := pactlCommand("list", "source-outputs").Output()
	if err != nil {
		return false, false
	}
	idx, curSource, ok := parseSourceOutputForPID(string(out), pid)
	if !ok || idx == "" {
		return false, false
	}
	_ = pactlCommand("set-source-output-mute", idx, "0").Run()
	_ = pactlCommand("set-source-output-volume", idx, "100%").Run()

	primaryID := ""
	if srcOut, serr := pactlCommand("list", "short", "sources").Output(); serr == nil {
		primaryID = parsePrimaryInputSourceID(string(srcOut))
	}
	if primaryID != "" && curSource != primaryID {
		if mOut, merr := pactlCommand("move-source-output", idx, "source.primary_input").CombinedOutput(); merr != nil {
			log.Printf("[voip] pactl move-source-output %s -> source.primary_input failed: %v (%s)", idx, merr, strings.TrimSpace(string(mOut)))
			return true, false
		}
		log.Printf("[voip] pinned source-output #%s (pid=%d) to source.primary_input (was source=%s)", idx, pid, curSource)
		return true, true
	}
	return true, false
}

func (v *VoIPManager) pinStreamToPrimaryInput(ctx context.Context, pid int) {
	if pid <= 0 {
		return
	}
	delays := []time.Duration{
		25 * time.Millisecond,
		50 * time.Millisecond,
		100 * time.Millisecond,
		200 * time.Millisecond,
		400 * time.Millisecond,
	}
	for _, d := range delays {
		select {
		case <-ctx.Done():
			return
		case <-time.After(d):
		}
		if found, moved := v.movePIDToPrimaryInput(pid); found {
			if moved {
				v.setPulseSourcePort(pulseSourcePortForOutputPort(v.currentPulsePort()))
			}
			return
		}
	}
}

func (v *VoIPManager) applyPIDVolume(pid int, volPct int) {
	if pid <= 0 {
		return
	}
	if _, err := exec.LookPath("pactl"); err != nil {
		return
	}
	out, err := pactlCommand("list", "sink-inputs").Output()
	if err != nil {
		return
	}
	idx, _, ok := parseSinkInputForPID(string(out), pid)
	if !ok || idx == "" {
		return
	}
	volArg := fmt.Sprintf("%d%%", clampCallVolume(volPct))
	if vOut, verr := pactlCommand("set-sink-input-volume", idx, volArg).CombinedOutput(); verr != nil {
		log.Printf("[voip] pactl set-sink-input-volume #%s %s failed: %v (%s)", idx, volArg, verr, strings.TrimSpace(string(vOut)))
	}
}

// movePIDToPrimaryOutput moves the PulseAudio sink-input owned by pid onto sink.primary_output
// and applies the calibrated call volume for the active route.
// Returns (found, moved).
func (v *VoIPManager) movePIDToPrimaryOutput(pid int, volPct int) (bool, bool) {
	if pid <= 0 {
		return false, false
	}
	if _, err := exec.LookPath("pactl"); err != nil {
		return false, false
	}
	out, err := pactlCommand("list", "sink-inputs").Output()
	if err != nil {
		return false, false
	}
	idx, curSink, ok := parseSinkInputForPID(string(out), pid)
	if !ok || idx == "" {
		return false, false
	}
	volArg := fmt.Sprintf("%d%%", clampCallVolume(volPct))
	_ = pactlCommand("set-sink-input-volume", idx, volArg).Run()

	primaryID := ""
	if sinksOut, serr := pactlCommand("list", "short", "sinks").Output(); serr == nil {
		primaryID = parsePrimaryOutputSinkID(string(sinksOut))
	}
	if primaryID == "" || curSink != primaryID {
		if mOut, merr := pactlCommand("move-sink-input", idx, "sink.primary_output").CombinedOutput(); merr != nil {
			log.Printf("[voip] pactl move-sink-input %s -> sink.primary_output failed: %v (%s)", idx, merr, strings.TrimSpace(string(mOut)))
			return true, false
		}
		log.Printf("[voip] pinned sink-input #%s (pid=%d, vol=%s) to sink.primary_output (was sink=%s)", idx, pid, volArg, curSink)
		return true, true
	}
	return true, false
}

// pinStreamToPrimaryOutput waits briefly for a newly spawned pacat stream to appear in
// PulseAudio, moves it onto sink.primary_output, sets the calibrated call volume, and forces
// the hardware voicecall + Receiver port switch so earpiece mode never blasts like a speaker.
func (v *VoIPManager) pinStreamToPrimaryOutput(ctx context.Context, pid int, overridePort string, onPinned func()) {
	if pid <= 0 {
		if onPinned != nil {
			onPinned()
		}
		return
	}
	portToApply := func() string {
		if overridePort != "" {
			return overridePort
		}
		return v.currentPulsePort()
	}
	volToApply := func() int {
		if overridePort == "output-speaker" {
			return v.volumeForRoute("speaker")
		}
		if overridePort == "output-earpiece" {
			return v.volumeForRoute("earpiece")
		}
		return v.currentCallVolume()
	}

	delays := []time.Duration{
		15 * time.Millisecond,
		25 * time.Millisecond,
		35 * time.Millisecond,
		50 * time.Millisecond,
		75 * time.Millisecond,
		100 * time.Millisecond,
		150 * time.Millisecond,
		200 * time.Millisecond,
		250 * time.Millisecond,
	}
	pinned := false
	for _, d := range delays {
		select {
		case <-ctx.Done():
			if onPinned != nil {
				onPinned()
			}
			return
		case <-time.After(d):
		}
		if found, moved := v.movePIDToPrimaryOutput(pid, volToApply()); found {
			wantPort := portToApply()
			needBounce := moved || overridePort != "" || wantPort == "output-earpiece"
			if !needBounce {
				if actualPort := v.activePrimaryOutputPort(); actualPort != "" && actualPort != wantPort {
					needBounce = true
				}
			}
			// Always bounce earpiece on initial live stream start (even if 60-fishwhatsapp.conf
			// already placed it on sink.primary_output so moved==false) because Fairphone 5
			// droid-hal/OHM can keep or reset the hardware Awinic amp in speaker mode when the
			// stream transitions from SUSPENDED -> RUNNING.
			if needBounce {
				v.routeMu.Lock()
				v.setPulsePortForced(wantPort)
				v.routeMu.Unlock()
			}
			pinned = true
			break
		}
	}
	if onPinned != nil {
		onPinned()
	}
	if !pinned {
		return
	}
	// Follow-up verification covering Sailfish OHM's 200ms delayed_port_change (ihf -> output-speaker)
	// triggered when QML Permissions / ringtone teardown fires right after call start on fast Wi-Fi.
	for _, wait := range []time.Duration{250 * time.Millisecond, 600 * time.Millisecond, 1200 * time.Millisecond} {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wantPort := portToApply()
		vol := volToApply()
		found, moved := v.movePIDToPrimaryOutput(pid, vol)
		actualPort := v.activePrimaryOutputPort()
		if (found && moved) || (actualPort != "" && actualPort != wantPort) {
			log.Printf("[voip] post-start verify: restoring sink.primary_output port %s -> %s (moved=%v)", actualPort, wantPort, moved)
			v.routeMu.Lock()
			v.setPulsePortForced(wantPort)
			if found {
				v.applyPIDVolume(pid, vol)
			}
			v.routeMu.Unlock()
		}
	}
}

// === Ringback & Disconnect Tone Synthesis ===
// Generates smooth 16 kHz ETSI ringback and call-end tones over PulseAudio before or after RTP media runs.
// appendToneSamples appends a smooth sine-wave tone (with soft raised-cosine fade-in/out to
// avoid clicks) onto dst at the given sample rate.
func appendToneSamples(dst []float32, sampleRate int, freqHz float64, durMs int, amp float32) []float32 {
	n := sampleRate * durMs / 1000
	if n <= 0 {
		return dst
	}
	fadeSamples := sampleRate * 12 / 1000 // 12 ms smooth edge envelope
	if fadeSamples*2 > n {
		fadeSamples = n / 2
	}
	start := len(dst)
	dst = append(dst, make([]float32, n)...)
	omega := 2.0 * math.Pi * freqHz / float64(sampleRate)
	for i := 0; i < n; i++ {
		env := 1.0
		if fadeSamples > 0 {
			if i < fadeSamples {
				env = 0.5 * (1.0 - math.Cos(math.Pi*float64(i)/float64(fadeSamples)))
			} else if i >= n-fadeSamples {
				rem := n - 1 - i
				env = 0.5 * (1.0 - math.Cos(math.Pi*float64(rem)/float64(fadeSamples)))
			}
		}
		dst[start+i] = float32(float64(amp) * env * math.Sin(omega*float64(i)))
	}
	return dst
}

func appendSilenceSamples(dst []float32, sampleRate int, durMs int) []float32 {
	n := sampleRate * durMs / 1000
	if n <= 0 {
		return dst
	}
	return append(dst, make([]float32, n)...)
}

func pcmFloat32ToBytes(pcm []float32) []byte {
	return pcmFloat32ScaledToBytes(pcm, 1.0)
}

func pcmFloat32ScaledToBytes(pcm []float32, gain float32) []byte {
	buf := make([]byte, len(pcm)*4)
	for i, sample := range pcm {
		sample *= gain
		if sample > 1.0 {
			sample = 1.0
		} else if sample < -1.0 {
			sample = -1.0
		}
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(sample))
	}
	return buf
}

// buildRingbackCycle creates one 4-second outgoing ringback cycle at 16 kHz:
// 1.0 s smooth 425 Hz tone (ETSI/PL standard) + 3.0 s silence.
func buildRingbackCycle(sampleRate int) []float32 {
	var pcm []float32
	pcm = appendToneSamples(pcm, sampleRate, 425.0, 1000, 0.22)
	pcm = appendSilenceSamples(pcm, sampleRate, 3000)
	return pcm
}

// buildEndTonePCM creates a brief audible tone when a call is rejected/busy or ended remotely.
func buildEndTonePCM(sampleRate int, wasAnswered bool) []float32 {
	var pcm []float32
	if wasAnswered {
		// Gentle descending two-tone disconnect cue
		pcm = appendToneSamples(pcm, sampleRate, 440.0, 130, 0.20)
		pcm = appendSilenceSamples(pcm, sampleRate, 50)
		pcm = appendToneSamples(pcm, sampleRate, 350.0, 170, 0.18)
		pcm = appendSilenceSamples(pcm, sampleRate, 80)
	} else {
		// 3 short busy/rejected beeps (425 Hz)
		for i := 0; i < 3; i++ {
			pcm = appendToneSamples(pcm, sampleRate, 425.0, 150, 0.22)
			pcm = appendSilenceSamples(pcm, sampleRate, 100)
		}
	}
	return pcm
}

func lookPlaybackPath() (string, error) {
	if p, err := exec.LookPath("fishwhatsapp-audio"); err == nil {
		return p, nil
	}
	return exec.LookPath("pacat")
}

func (v *VoIPManager) startRingback(call *meowcaller.Call, route string) {
	pacatPath, err := lookPlaybackPath()
	if err != nil {
		return
	}

	v.enterVoiceCallAudioProfile(pulsePortForRoute(route))

	v.mu.Lock()
	if v.currentCall != call || v.audioStarted {
		v.mu.Unlock()
		return
	}
	v.stopRingbackLocked()
	ringCtx, cancel := context.WithCancel(context.Background())
	cmd := exec.Command(pacatPath,
		"--playback",
		"--format=float32le",
		"--rate=16000",
		"--channels=1",
		"--latency-msec=40",
		"--stream-name=FishWhatsApp Ringback",
		"--property=media.role=phone",
		"-d", "sink.primary_output",
	)
	stderr, _ := cmd.StderrPipe()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		v.mu.Unlock()
		return
	}
	if err := cmd.Start(); err != nil {
		cancel()
		v.mu.Unlock()
		log.Printf("[voip] start ringback pacat failed: %v", err)
		return
	}
	v.ringCmd = cmd
	v.ringCancel = cancel
	pid := cmd.Process.Pid
	v.mu.Unlock()

	go logCmdStderr("pacat-ringback", stderr)
	pinnedCh := make(chan struct{})
	go v.pinStreamToPrimaryOutput(ringCtx, pid, "", func() { close(pinnedCh) })
	go v.watchAudioRoute(ringCtx)
	log.Printf("[voip] outgoing ringback tone started (route=%s, pid=%d)", route, pid)

	go func() {
		defer func() {
			_ = stdin.Close()
			_ = cmd.Wait()
		}()
		const sampleRate = 16000
		const chunkSamples = 320 // 20 ms
		// Prime PulseAudio with 20ms of silence and wait briefly until the stream is pinned to
		// sink.primary_output + earpiece Receiver mode before emitting the first audible tone.
		_, _ = stdin.Write(pcmFloat32ToBytes(make([]float32, chunkSamples)))
		select {
		case <-pinnedCh:
		case <-ringCtx.Done():
			return
		case <-time.After(300 * time.Millisecond):
		}

		cycle := buildRingbackCycle(sampleRate)
		offset := 0

		writeChunk := func() bool {
			end := offset + chunkSamples
			var chunk []float32
			if end <= len(cycle) {
				chunk = cycle[offset:end]
				offset = end
				if offset >= len(cycle) {
					offset = 0
				}
			} else {
				chunk = make([]float32, 0, chunkSamples)
				chunk = append(chunk, cycle[offset:]...)
				rem := chunkSamples - len(chunk)
				chunk = append(chunk, cycle[:rem]...)
				offset = rem
			}
			if _, werr := stdin.Write(pcmFloat32ToBytes(chunk)); werr != nil {
				return false
			}
			return true
		}

		// Prefill 60 ms so playback starts immediately without underrun
		for i := 0; i < 3; i++ {
			if ringCtx.Err() != nil || !writeChunk() {
				return
			}
		}

		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ringCtx.Done():
				return
			case <-ticker.C:
				if !writeChunk() {
					return
				}
			}
		}
	}()
}

func (v *VoIPManager) stopRingbackLocked() {
	if v.ringCancel != nil {
		v.ringCancel()
		v.ringCancel = nil
	}
	if v.ringCmd != nil && v.ringCmd.Process != nil {
		_ = v.ringCmd.Process.Kill()
	}
	v.ringCmd = nil
}

func (v *VoIPManager) stopEndToneLocked() {
	if v.endToneCancel != nil {
		v.endToneCancel()
		v.endToneCancel = nil
	}
}

func (v *VoIPManager) playEndTone(route string, reason string, wasAnswered bool) {
	pacatPath, err := lookPlaybackPath()
	if err != nil {
		v.setPulsePort("output-speaker")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	v.mu.Lock()
	if v.currentCall != nil {
		v.mu.Unlock()
		cancel()
		return
	}
	v.stopEndToneLocked()
	v.endToneCancel = cancel
	v.mu.Unlock()

	defer func() {
		cancel()
		v.mu.Lock()
		noActiveCall := v.currentCall == nil
		v.mu.Unlock()
		if noActiveCall {
			v.restoreDefaultAudioProfile()
		}
	}()

	v.enterVoiceCallAudioProfile(pulsePortForRoute(route))
	cmd := exec.CommandContext(ctx, pacatPath,
		"--playback",
		"--format=float32le",
		"--rate=16000",
		"--channels=1",
		"--latency-msec=40",
		"--stream-name=FishWhatsApp EndTone",
		"--property=media.role=phone",
		"-d", "sink.primary_output",
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	if err := cmd.Start(); err != nil {
		return
	}
	port := pulsePortForRoute(route)
	pinnedCh := make(chan struct{})
	go v.pinStreamToPrimaryOutput(ctx, cmd.Process.Pid, port, func() { close(pinnedCh) })

	// Prime with 20ms silence until pinned to Receiver/Speaker port
	_, _ = stdin.Write(pcmFloat32ToBytes(make([]float32, 320)))
	select {
	case <-pinnedCh:
	case <-ctx.Done():
		_ = stdin.Close()
		_ = cmd.Wait()
		return
	case <-time.After(250 * time.Millisecond):
	}

	pcm := buildEndTonePCM(16000, wasAnswered)
	_, _ = stdin.Write(pcmFloat32ToBytes(pcm))
	_ = stdin.Close()
	_ = cmd.Wait()
	log.Printf("[voip] played end tone (reason=%s, answered=%v, route=%s)", reason, wasAnswered, route)
}

// === Full-Duplex PulseAudio Audio Bridge ===
// Pumps non-blocking microphone PCM into meowcaller and plays decoded remote MLow speech via fishwhatsapp-audio.
// bufferedMicSource continuously drains parec in a background goroutine into a tiny
// ring channel so meowcaller's 60ms RTP send loop never blocks or accumulates pipe lag.
type bufferedMicSource struct {
	rc          io.ReadCloser
	muted       *atomic.Bool
	onZeroAudio func()
	frames      chan []float32
	done        chan struct{}
	once        sync.Once
}

func newBufferedMicSource(rc io.ReadCloser, muted *atomic.Bool, onZeroAudio func()) *bufferedMicSource {
	b := &bufferedMicSource{
		rc:          rc,
		muted:       muted,
		onZeroAudio: onZeroAudio,
		frames:      make(chan []float32, 3),
		done:        make(chan struct{}),
	}
	go b.pump()
	return b
}

func lookCapturePath() (string, []string, error) {
	// Prefer fishwhatsapp-audio (hardlink to pacat matched by 60-fishwhatsapp.conf -> policy.group=call)
	// with --record so the capture stream is never classified into policy.group=player (exe=pacat).
	if p, err := exec.LookPath("fishwhatsapp-audio"); err == nil {
		return p, []string{"--record"}, nil
	}
	p, err := exec.LookPath("parec")
	return p, nil, err
}

func (b *bufferedMicSource) pump() {
	defer close(b.done)
	raw := make([]byte, meowcaller.FrameSamples*2)
	var framesRead int
	var diagPeak float64
	var diagSumSq float64
	var diagSamples int
	diagStage := 0
	for {
		n, err := io.ReadFull(b.rc, raw)
		if n > 0 {
			if n < len(raw) {
				clear(raw[n:])
			}
			frame := make([]float32, meowcaller.FrameSamples)
			if !b.muted.Load() {
				for i := range frame {
					s := float32(int16(binary.LittleEndian.Uint16(raw[2*i:]))) / 32768.0
					frame[i] = s
					if diagStage < 2 {
						fs := math.Abs(float64(s))
						if fs > diagPeak {
							diagPeak = fs
						}
						diagSumSq += fs * fs
						diagSamples++
					}
				}
			}
			framesRead++
			if diagStage == 0 && framesRead >= 16 {
				rms := 0.0
				if diagSamples > 0 {
					rms = math.Sqrt(diagSumSq / float64(diagSamples))
				}
				mutedNow := b.muted.Load()
				log.Printf("[voip] mic live check (~1s): frames=%d peak=%.4f rms=%.4f muted=%v", framesRead, diagPeak, rms, mutedNow)
				if diagPeak == 0 && !mutedNow && b.onZeroAudio != nil {
					log.Printf("[voip] mic live check detected silent input; attempting PulseAudio source recovery")
					go b.onZeroAudio()
					diagPeak = 0
					diagSumSq = 0
					diagSamples = 0
					diagStage = 1
				} else {
					diagStage = 2
				}
			} else if diagStage == 1 && framesRead >= 40 {
				rms := 0.0
				if diagSamples > 0 {
					rms = math.Sqrt(diagSumSq / float64(diagSamples))
				}
				log.Printf("[voip] mic live check (post-recovery): frames=%d peak=%.4f rms=%.4f muted=%v", framesRead, diagPeak, rms, b.muted.Load())
				diagStage = 2
			}
			select {
			case b.frames <- frame:
			default:
				select {
				case <-b.frames:
				default:
				}
				select {
				case b.frames <- frame:
				default:
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func (b *bufferedMicSource) ReadFrame() ([]float32, error) {
	select {
	case f := <-b.frames:
		return f, nil
	default:
		select {
		case <-b.done:
			return nil, io.EOF
		default:
			return nil, nil
		}
	}
}

func (b *bufferedMicSource) Close() error {
	var err error
	b.once.Do(func() {
		err = b.rc.Close()
	})
	return err
}

func logCmdStderr(tag string, rc io.ReadCloser) {
	if rc == nil {
		return
	}
	data, _ := io.ReadAll(io.LimitReader(rc, 8192))
	_ = rc.Close()
	if s := strings.TrimSpace(string(data)); s != "" {
		log.Printf("[voip] %s stderr: %s", tag, s)
	}
}

func (v *VoIPManager) startAudioBridge(call *meowcaller.Call, route string) {
	v.mu.Lock()
	if v.audioStarted || v.currentCall != call {
		v.mu.Unlock()
		return
	}
	v.stopRingbackLocked()
	v.stopEndToneLocked()
	audioCtx, audioCancel := context.WithCancel(context.Background())
	v.audioCancel = audioCancel
	v.audioStarted = true
	v.mu.Unlock()

	v.enterVoiceCallAudioProfile(pulsePortForRoute(route))

	// 1) Speaker output via fishwhatsapp-audio (symlink to pacat classified into policy.group=call)
	if pacatPath, err := lookPlaybackPath(); err == nil {
		spkCmd := exec.Command(pacatPath,
			"--playback",
			"--format=float32le",
			"--rate=16000",
			"--channels=1",
			"--latency-msec=20",
			"--stream-name=FishWhatsApp Call",
			"--property=media.role=phone",
			"-d", "sink.primary_output",
		)
		spkStderr, _ := spkCmd.StderrPipe()
		if stdin, err := spkCmd.StdinPipe(); err == nil {
			if err := spkCmd.Start(); err == nil {
				go logCmdStderr("pacat", spkStderr)
				v.mu.Lock()
				v.spkCmd = spkCmd
				v.spkStdin = stdin
				v.mu.Unlock()

				go v.pinStreamToPrimaryOutput(audioCtx, spkCmd.Process.Pid, "", nil)
				go v.watchAudioRoute(audioCtx)

				call.Receive(meowcaller.SinkFunc(func(pcm []float32) {
					if len(pcm) == 0 {
						return
					}
					buf := pcmFloat32ScaledToBytes(pcm, v.pcmGainForCurrentRoute())
					v.mu.RLock()
					w := v.spkStdin
					v.mu.RUnlock()
					if w != nil {
						_, _ = w.Write(buf)
					}
				}))
				log.Printf("[voip] PulseAudio speaker bridge started (16kHz float32le, pid=%d)", spkCmd.Process.Pid)
			} else {
				log.Printf("[voip] start pacat failed: %v", err)
			}
		}
	} else {
		log.Printf("[voip] pacat not found in PATH: %v", err)
	}

	// 2) Microphone input via fishwhatsapp-audio --record (policy.group=call; falls back to parec)
	if capPath, capPrefixArgs, err := lookCapturePath(); err == nil {
		capArgs := append(append([]string(nil), capPrefixArgs...),
			"--format=s16le",
			"--rate=16000",
			"--channels=1",
			"--latency-msec=20",
			"--stream-name=FishWhatsApp Mic",
			"--property=media.role=phone",
			"-d", "source.primary_input",
		)
		micCmd := exec.Command(capPath, capArgs...)
		micStderr, _ := micCmd.StderrPipe()
		if stdout, err := micCmd.StdoutPipe(); err == nil {
			if err := micCmd.Start(); err == nil {
				go logCmdStderr("mic", micStderr)
				v.mu.Lock()
				v.micCmd = micCmd
				v.mu.Unlock()
				micPID := micCmd.Process.Pid
				src := newBufferedMicSource(stdout, &v.mutedFlag, func() {
					v.setPulseCardProfile("default")
					v.setPulseSourcePortForced(pulseSourcePortForOutputPort(v.currentPulsePort()))
					v.movePIDToPrimaryInput(micPID)
				})
				call.Play(src)
				go v.pinStreamToPrimaryInput(audioCtx, micPID)
				log.Printf("[voip] PulseAudio mic bridge started (%s, 16kHz s16le non-blocking, pid=%d)", filepath.Base(capPath), micPID)
			} else {
				log.Printf("[voip] start mic capture (%s) failed: %v", capPath, err)
			}
		}
	} else {
		log.Printf("[voip] fishwhatsapp-audio/parec not found in PATH: %v", err)
	}
}

// === GStreamer H.264 Video Bridge & Media Cleanup ===
// Decodes remote H.264 access units to JPEG frames, captures Sailfish front camera video, and tears down subprocesses.
func (v *VoIPManager) startVideoReceiverOnly(call *meowcaller.Call) {
	v.mu.Lock()
	if v.decCmd != nil || v.currentCall != call {
		v.mu.Unlock()
		return
	}
	v.mu.Unlock()

	gstPath, err := exec.LookPath("gst-launch-1.0")
	if err != nil {
		log.Printf("[voip] gst-launch-1.0 unavailable on device; video decode disabled")
		return
	}
	// Decode incoming Annex-B H.264 access units to JPEG frames written atomically to remote_video.jpg
	decCmd := exec.Command(gstPath, "-q",
		"fdsrc", "!", "video/x-h264,stream-format=byte-stream", "!",
		"h264parse", "!", "avdec_h264", "!",
		"videoconvert", "!", "jpegenc", "quality=75", "!",
		"multifilesink", "location="+v.remoteJPGPath, "max-files=1",
	)
	stdin, err := decCmd.StdinPipe()
	if err != nil {
		return
	}
	if err := decCmd.Start(); err != nil {
		log.Printf("[voip] gstreamer h264 decoder failed: %v", err)
		return
	}
	v.mu.Lock()
	v.decCmd = decCmd
	v.decStdin = stdin
	v.mu.Unlock()

	call.ReceiveVideo(meowcaller.VideoSinkFunc(func(au []byte) {
		if len(au) == 0 {
			return
		}
		v.mu.RLock()
		w := v.decStdin
		v.mu.RUnlock()
		if w != nil {
			_, _ = w.Write(au)
			v.remoteJPGSeq.Add(1)
		}
	}))
	log.Printf("[voip] GStreamer remote H.264 video decoder started")
}

func (v *VoIPManager) startVideoBridge(call *meowcaller.Call, sendCamera bool) {
	v.startVideoReceiverOnly(call)
	if !sendCamera {
		return
	}
	v.mu.Lock()
	if v.videoStarted || v.currentCall != call {
		v.mu.Unlock()
		return
	}
	v.videoStarted = true
	v.snap.SendingVideo = true
	v.mu.Unlock()

	gstPath, err := exec.LookPath("gst-launch-1.0")
	if err != nil {
		log.Printf("[voip] gst-launch-1.0 unavailable on device; camera capture disabled")
		v.mu.Lock()
		v.videoStarted = false
		v.snap.SendingVideo = false
		v.mu.Unlock()
		return
	}
	// Front camera via Sailfish droidcamsrc -> H.264 byte-stream Annex B -> stdout
	camCmd := exec.Command(gstPath, "-q",
		"droidcamsrc", "camera-device=1", "mode=2", "!",
		"video/x-raw,width=480,height=640,framerate=15/1", "!",
		"droidvenc", "bitrate=600000", "!",
		"h264parse", "config-interval=1", "!",
		"video/x-h264,stream-format=byte-stream,alignment=au", "!",
		"fdsink", "fd=1",
	)
	stdout, err := camCmd.StdoutPipe()
	if err != nil {
		return
	}
	if err := camCmd.Start(); err != nil {
		log.Printf("[voip] camera capture failed to start: %v", err)
		return
	}
	v.mu.Lock()
	v.camCmd = camCmd
	v.mu.Unlock()

	go v.pumpAnnexBToCall(call, stdout)
	log.Printf("[voip] Sailfish front camera H.264 capture started")
}

// pumpAnnexBToCall splits an Annex-B byte-stream on 00 00 00 01 boundaries into access units for meowcaller.SendVideo
func (v *VoIPManager) pumpAnnexBToCall(call *meowcaller.Call, r io.Reader) {
	startCode := []byte{0x00, 0x00, 0x00, 0x01}
	buf := make([]byte, 64*1024)
	var acc []byte
	for {
		n, err := r.Read(buf)
		if n > 0 {
			acc = append(acc, buf[:n]...)
			for {
				idx := bytes.Index(acc, startCode)
				if idx < 0 {
					break
				}
				next := bytes.Index(acc[idx+4:], startCode)
				if next < 0 {
					break
				}
				end := idx + 4 + next
				nal := make([]byte, end-idx)
				copy(nal, acc[idx:end])
				acc = acc[end:]
				_ = call.SendVideo(nal)
			}
		}
		if err != nil {
			return
		}
	}
}

func (v *VoIPManager) stopCameraLocked() {
	if v.camCmd != nil && v.camCmd.Process != nil {
		_ = v.camCmd.Process.Kill()
		_ = v.camCmd.Wait()
	}
	v.camCmd = nil
	v.videoStarted = false
}

func (v *VoIPManager) stopMediaLocked() {
	v.stopRingbackLocked()
	if v.audioCancel != nil {
		v.audioCancel()
		v.audioCancel = nil
	}

	if v.micCmd != nil && v.micCmd.Process != nil {
		_ = v.micCmd.Process.Kill()
		_ = v.micCmd.Wait()
	}
	v.micCmd = nil

	if v.spkStdin != nil {
		_ = v.spkStdin.Close()
		v.spkStdin = nil
	}
	if v.spkCmd != nil && v.spkCmd.Process != nil {
		_ = v.spkCmd.Process.Kill()
		_ = v.spkCmd.Wait()
	}
	v.spkCmd = nil

	v.stopCameraLocked()

	if v.decStdin != nil {
		_ = v.decStdin.Close()
		v.decStdin = nil
	}
	if v.decCmd != nil && v.decCmd.Process != nil {
		_ = v.decCmd.Process.Kill()
		_ = v.decCmd.Wait()
	}
	v.decCmd = nil

	v.audioStarted = false
	_ = os.Remove(v.remoteJPGPath)
}

func (v *VoIPManager) RemoteVideoPath() string {
	return v.remoteJPGPath
}

var _ = fmt.Sprintf

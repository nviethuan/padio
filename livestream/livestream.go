package livestream

import (
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
)

var rtcConfig = webrtc.Configuration{
	ICEServers: []webrtc.ICEServer{{URLs: []string{"stun:stun.l.google.com:19302"}}},
}

var streamToken = os.Getenv("STREAM_TOKEN") // OBS gửi qua Bearer token

// Stream giữ track của publisher (OBS) để forward cho viewer
type Stream struct {
	mu    sync.RWMutex
	pc    *webrtc.PeerConnection
	video *webrtc.TrackLocalStaticRTP
	audio *webrtc.TrackLocalStaticRTP
}

var stream = &Stream{}

func (s *Stream) tryStart(pc *webrtc.PeerConnection) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pc != nil {
		return false
	}
	s.pc = pc
	return true
}

func (s *Stream) stop(pc *webrtc.PeerConnection) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pc == pc {
		s.pc, s.video, s.audio = nil, nil, nil
	}
}

func (s *Stream) setTrack(kind webrtc.RTPCodecType, t *webrtc.TrackLocalStaticRTP) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if kind == webrtc.RTPCodecTypeVideo {
		s.video = t
	} else {
		s.audio = t
	}
}

func (s *Stream) tracks() []webrtc.TrackLocal {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []webrtc.TrackLocal
	if s.video != nil {
		out = append(out, s.video)
	}
	if s.audio != nil {
		out = append(out, s.audio)
	}
	return out
}

func negotiate(pc *webrtc.PeerConnection, offer string) (string, error) {
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer, SDP: offer,
	}); err != nil {
		return "", err
	}
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		return "", err
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(answer); err != nil {
		return "", err
	}
	<-gathered
	return pc.LocalDescription().SDP, nil
}

func writeSDP(w http.ResponseWriter, location, sdp string) {
	w.Header().Set("Content-Type", "application/sdp")
	if location != "" {
		w.Header().Set("Location", location)
	}
	w.WriteHeader(http.StatusCreated)
	io.WriteString(w, sdp)
}

// ---------- WHIP: OBS đẩy stream lên ----------

func whipHandler(w http.ResponseWriter, r *http.Request) {
	if streamToken != "" && r.Header.Get("Authorization") != "Bearer "+streamToken {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	switch r.Method {
	case http.MethodDelete: // OBS bấm Stop
		stream.mu.RLock()
		pc := stream.pc
		stream.mu.RUnlock()
		if pc != nil {
			pc.Close()
		}
		w.WriteHeader(http.StatusOK)
		return
	case http.MethodPost:
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil || !strings.Contains(r.Header.Get("Content-Type"), "application/sdp") {
		http.Error(w, "need application/sdp", http.StatusBadRequest)
		return
	}

	pc, err := webrtc.NewPeerConnection(rtcConfig)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	if !stream.tryStart(pc) {
		pc.Close()
		http.Error(w, "đã có stream đang phát", http.StatusConflict)
		return
	}

	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		log.Printf("OBS state: %s", s)
		if s == webrtc.PeerConnectionStateFailed ||
			s == webrtc.PeerConnectionStateClosed ||
			s == webrtc.PeerConnectionStateDisconnected {
			stream.stop(pc)
			pc.Close()
		}
	})

	pc.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		log.Printf("OBS track: %s %s", remote.Kind(), remote.Codec().MimeType)

		local, err := webrtc.NewTrackLocalStaticRTP(
			remote.Codec().RTPCodecCapability, remote.Kind().String(), "obs",
		)
		if err != nil {
			return
		}
		stream.setTrack(remote.Kind(), local)

		// Xin keyframe định kỳ để viewer vào sau có hình nhanh
		if remote.Kind() == webrtc.RTPCodecTypeVideo {
			go func() {
				t := time.NewTicker(2 * time.Second)
				defer t.Stop()
				for range t.C {
					if err := pc.WriteRTCP([]rtcp.Packet{
						&rtcp.PictureLossIndication{MediaSSRC: uint32(remote.SSRC())},
					}); err != nil {
						return
					}
				}
			}()
		}

		buf := make([]byte, 1500)
		for {
			n, _, err := remote.Read(buf)
			if err != nil {
				return
			}
			if _, err := local.Write(buf[:n]); err != nil && !errors.Is(err, io.ErrClosedPipe) {
				return
			}
		}
	})

	sdp, err := negotiate(pc, string(body))
	if err != nil {
		stream.stop(pc)
		pc.Close()
		http.Error(w, err.Error(), 500)
		return
	}
	writeSDP(w, "/whip", sdp)
}

// ---------- WHEP: viewer xem ----------

func whepHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tracks := stream.tracks()
	if len(tracks) == 0 {
		http.Error(w, "stream chưa phát", http.StatusNotFound)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "bad body", 400)
		return
	}

	pc, err := webrtc.NewPeerConnection(rtcConfig)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s == webrtc.PeerConnectionStateFailed ||
			s == webrtc.PeerConnectionStateClosed ||
			s == webrtc.PeerConnectionStateDisconnected {
			pc.Close()
		}
	})

	for _, t := range tracks {
		sender, err := pc.AddTrack(t)
		if err != nil {
			pc.Close()
			http.Error(w, err.Error(), 500)
			return
		}
		go func() { // bắt buộc đọc RTCP
			buf := make([]byte, 1500)
			for {
				if _, _, err := sender.Read(buf); err != nil {
					return
				}
			}
		}()
	}

	sdp, err := negotiate(pc, string(body))
	if err != nil {
		pc.Close()
		http.Error(w, err.Error(), 500)
		return
	}
	writeSDP(w, "", sdp)
}

func main() {
	http.HandleFunc("/whip", whipHandler)
	http.HandleFunc("/whep", whepHandler)
	http.Handle("/", http.FileServer(http.Dir("./static")))

	log.Println("Live server: http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}

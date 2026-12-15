// Sends takes of the voice to a browser as the hub sends them to the phone (hub/call.go), part
// by part as the node made them, and keeps what was sent and what the browser played.
//
//	player START MODE OUT TAKE.wav...
//
// START is how many ms of a take must be in before it starts: 0 as before 2026-12-15, 200 as now.
// MODE is live, with nothing sent between takes, as the hub does, or fill, with silence sent.
// build.sh builds it with the hub's own Opus settings (hub/opus.go).
package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

type take struct {
	Chunks [][2]float64 `json:"chunks"`
}

func readWav(p string) []int16 {
	b, _ := os.ReadFile(p)
	b = b[44:]
	o := make([]int16, len(b)/2)
	for i := range o {
		o[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	return o
}

func main() {
	startWith, _ := strconv.Atoi(os.Args[1])
	mode, out, takes := os.Args[2], os.Args[3], os.Args[4:]
	engine := &webrtc.MediaEngine{}
	engine.RegisterCodec(webrtc.RTPCodecParameters{RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: rtpRate, Channels: 2, SDPFmtpLine: phoneOpus}, PayloadType: 111}, webrtc.RTPCodecTypeAudio)
	api := webrtc.NewAPI(webrtc.WithMediaEngine(engine))
	page, _ := os.ReadFile("page.html")
	done := make(chan bool)
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write(page)
	})
	http.HandleFunc("/result", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		os.WriteFile(out+".f32", b, 0o644)
		os.WriteFile(out+".stats.json", []byte(r.Header.Get("X-Stats")), 0o644)
		close(done)
	})
	finished := false
	http.HandleFunc("/finished", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, finished) })
	http.HandleFunc("/offer", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		pc, err := api.NewPeerConnection(webrtc.Configuration{})
		if err != nil {
			panic(err)
		}
		track, _ := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: rtpRate, Channels: 2}, "voice", "ringback")
		pc.AddTrack(track)
		up := make(chan bool, 4)
		pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
			if s == webrtc.PeerConnectionStateConnected {
				up <- true
			}
		})
		if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: string(b)}); err != nil {
			panic(err)
		}
		answer, _ := pc.CreateAnswer(nil)
		g := webrtc.GatheringCompletePromise(pc)
		pc.SetLocalDescription(answer)
		<-g
		json.NewEncoder(w).Encode(pc.LocalDescription())
		go func() {
			<-up
			time.Sleep(time.Second)
			enc, _ := newOpusEncoder()
			var log []map[string]any
			packets := 0
			began := time.Now()
			ticker := time.NewTicker(20 * time.Millisecond)
			silent := make([]int16, 480)
			pk, _ := os.Create(out + ".packets")
			send := func(pcm []int16) {
				if d, err := enc.encode(pcm); err == nil {
					binary.Write(pk, binary.LittleEndian, uint16(len(d)))
					pk.Write(d)
					packets++
					track.WriteSample(media.Sample{Data: d, Duration: 20 * time.Millisecond})
				}
			}
			for _, name := range takes {
				var t take
				j, _ := os.ReadFile(strings.TrimSuffix(name, ".wav") + ".json")
				json.Unmarshal(j, &t)
				pcm := readWav(name)
				for len(pcm)%480 != 0 {
					pcm = append(pcm, 0)
				}
				start, sent, dry, held := time.Now(), 0, 0, true
				for range ticker.C {
					el := time.Since(start).Seconds() + t.Chunks[0][1] // the first chunk lands now
					have := 0
					for i, c := range t.Chunks {
						if c[1] <= el {
							if i+1 < len(t.Chunks) {
								have = int(t.Chunks[i+1][0])
							} else {
								have = len(pcm)
							}
						}
					}
					if held && have < min(startWith*24, len(pcm)) {
						if mode == "fill" {
							send(silent)
						}
						continue
					}
					held = false
					if sent+480 > have {
						dry++
						if mode == "fill" {
							send(silent)
						}
						continue
					}
					if sent == 0 {
						log = append(log, map[string]any{"take": name, "at": time.Since(began).Seconds(), "packet": packets})
					}
					send(pcm[sent : sent+480])
					sent += 480
					if sent >= len(pcm) {
						break
					}
				}
				log[len(log)-1]["dry"], log[len(log)-1]["end"] = dry, packets
				for until := time.Now().Add(4 * time.Second); time.Now().Before(until); {
					<-ticker.C
					if mode == "fill" {
						send(silent)
					}
				}
			}
			b, _ := json.Marshal(log)
			os.WriteFile(out+".log.json", b, 0o644)
			finished = true
		}()
	})
	go http.ListenAndServe("127.0.0.1:"+os.Getenv("PORT"), nil)
	fmt.Println("up")
	<-done
	time.Sleep(200 * time.Millisecond)
}

package main

import (
	"fmt"
	"runtime"
	"sort"
	"testing"
	"time"
)

// TestLoadAndScalingProfiles simulates multi-room & crowded-room WebSocket fan-out
// on the real Hub (using distinct simulated IPs so production rate limits stay intact).
func TestLoadAndScalingProfiles(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping load profile in -short mode")
	}

	profiles := []struct {
		name         string
		rooms        int
		peersPerRoom int
		msgsPerRoom  int
	}{
		{"Small (1 room x 20 max peers)", 1, 20, 20},
		{"Medium (10 rooms x 10 peers = 100)", 10, 10, 20},
		{"Large (25 rooms x 12 peers = 300)", 25, 12, 15},
		{"Heavy (50 rooms x 20 peers = 1,000)", 50, 20, 10},
	}

	for _, p := range profiles {
		t.Run(p.name, func(t *testing.T) {
			runtime.GC()
			var memBefore runtime.MemStats
			runtime.ReadMemStats(&memBefore)

			h := newHub()
			defer h.close()

			totalPeers := 0
			owners := make([]*Client, 0, p.rooms)
			allClients := make([]*Client, 0, p.rooms*p.peersPerRoom)

			startSetup := time.Now()
			for rIdx := 0; rIdx < p.rooms; rIdx++ {
				owner := &Client{
					id:   randomID("p"),
					ip:   fmt.Sprintf("10.0.%d.%d", rIdx/250, (rIdx%250)+1),
					hub:  h,
					send: make(chan []byte, 64),
				}
				h.createRoom(owner, createRoomPayload{
					Name:     fmt.Sprintf("Host%d", rIdx),
					RoomName: fmt.Sprintf("Room %d", rIdx),
				})
				if owner.room == nil {
					t.Fatalf("room %d failed to create", rIdx)
				}
				inv := owner.room.inviteToken
				owners = append(owners, owner)
				allClients = append(allClients, owner)
				totalPeers++

				for pIdx := 1; pIdx < p.peersPerRoom; pIdx++ {
					c := &Client{
						id:   randomID("p"),
						ip:   fmt.Sprintf("10.%d.%d.%d", 1+rIdx/200, rIdx%200, pIdx),
						hub:  h,
						send: make(chan []byte, 64),
					}
					h.joinRoom(c, joinRoomPayload{
						Name:        fmt.Sprintf("U%d_%d", rIdx, pIdx),
						InviteToken: inv,
					})
					if c.room == nil {
						t.Fatalf("peer %d failed to join room %d", pIdx, rIdx)
					}
					allClients = append(allClients, c)
					totalPeers++
				}
			}
			setupDur := time.Since(startSetup)

			// Drain join/system messages before measuring chat broadcast latency.
			drainAll(allClients)

			// Measure broadcast fan-out latency across all rooms.
			latencies := make([]time.Duration, 0, p.rooms*p.msgsPerRoom)
			totalDelivered := 0
			startBurst := time.Now()
			for m := 0; m < p.msgsPerRoom; m++ {
				for rIdx, owner := range owners {
					t0 := time.Now()
					h.sendChat(owner, chatPayload{Text: fmt.Sprintf("sync check msg %d in room %d", m, rIdx)})
					latencies = append(latencies, time.Since(t0))
				}
				// Simulate writePump draining each client's outbound queue.
				totalDelivered += drainAll(allClients)
			}
			burstDur := time.Since(startBurst)

			// Measure heartbeat fan-out time when all rooms are playing media.
			for _, owner := range owners {
				h.setMedia(owner, setMediaPayload{Type: "youtube", URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", Title: "Demo"})
			}
			drainAll(allClients)
			hbStart := time.Now()
			h.broadcastHeartbeats()
			hbDur := time.Since(hbStart)
			hbDelivered := drainAll(allClients)

			runtime.GC()
			var memAfter runtime.MemStats
			runtime.ReadMemStats(&memAfter)

			sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
			p50 := latencies[len(latencies)*50/100]
			p95 := latencies[len(latencies)*95/100]
			p99 := latencies[len(latencies)*99/100]

			heapDeltaMB := float64(int64(memAfter.HeapAlloc)-int64(memBefore.HeapAlloc)) / (1024 * 1024)
			msgsPerSec := float64(totalDelivered) / burstDur.Seconds()

			t.Logf("setup=%s | peers=%d rooms=%d | heapDelta=%.2f MB (%.1f KB/peer) | fanout=%d msgs in %s (%.0f msg/s) | sendChat p50=%s p95=%s p99=%s | heartbeat=%s (%d delivered)",
				setupDur.Round(time.Millisecond),
				totalPeers, p.rooms,
				heapDeltaMB, (heapDeltaMB*1024)/float64(totalPeers),
				totalDelivered, burstDur.Round(time.Millisecond), msgsPerSec,
				p50, p95, p99,
				hbDur, hbDelivered,
			)
		})
	}
}

func drainAll(clients []*Client) int {
	n := 0
	for _, c := range clients {
		for {
			select {
			case <-c.send:
				n++
			default:
				goto next
			}
		}
	next:
	}
	return n
}

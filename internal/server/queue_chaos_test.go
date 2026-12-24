package server

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"testing"
	"time"
)

// 好几个人一起乱来：边发边撤回、“现在就说”、停下，那边随时答完。最后每一条都恰好有一个去处：发给了它、告诉了它，或者撤回了；
// 中间任何时候读，同一条都不出现两次，也不会没在答、又不说为什么停着。
func TestQueueChaos(t *testing.T) {
	const writers, each = 4, 10
	name := func(w, i int) string { return fmt.Sprintf("m_w%dnn%05d", w, i) }
	for seed := range 3 {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			h := newHarness(t)
			f := newCue(t, h)
			a := h.say("", "m_start000", "起头")
			stop := make(chan struct{})
			var bg, wg sync.WaitGroup
			bg.Go(func() { // 那边一轮一轮地答完
				rng := rand.New(rand.NewSource(int64(seed)))
				for n := 1; ; {
					f.mu.Lock()
					ch := f.lines[fmt.Sprintf("run-%d", n)]
					f.mu.Unlock()
					if ch != nil {
						time.Sleep(time.Duration(rng.Intn(12)) * time.Millisecond)
						ch <- map[string]any{"event": "run.completed", "output": "好"}
						n++
						continue
					}
					select {
					case <-stop:
						return
					case <-time.After(time.Millisecond):
					}
				}
			})
			bg.Go(func() { // 页面一直在读
				for {
					select {
					case <-stop:
						return
					default:
					}
					v := h.view(a.Chat)
					seen := map[string]bool{"": true}
					for _, m := range v.Chat.Messages {
						if m.ID != "" && seen[m.ID] {
							t.Errorf("同一条出现两次：%s", v.line())
						}
						seen[m.ID] = true
					}
					for _, q := range v.Chat.Queue {
						if seen[q.ID] {
							t.Errorf("说过了还排着：%s", v.line())
						}
						seen[q.ID] = true
					}
					if v.Run == "" && len(v.Chat.Waiting()) > 0 && v.Held == "" {
						t.Errorf("没在答、也没说为什么停着：%s", v.line())
					}
				}
			})
			var mu sync.Mutex
			back := map[string]int{}
			for w := range writers {
				wg.Go(func() {
					rng := rand.New(rand.NewSource(int64(seed*100 + w)))
					for i := range each {
						id := name(w, i)
						b, _ := json.Marshal(map[string]any{"chat": a.Chat, "id": id, "text": id})
						for {
							rec := h.do("POST", "/api/v1/chats/send", string(b))
							if rec.Code == 200 {
								break
							}
							if !strings.Contains(rec.Body.String(), "queue_full") {
								t.Errorf("发送：%d %s", rec.Code, rec.Body)
								return
							}
							time.Sleep(3 * time.Millisecond)
						}
						switch rng.Intn(5) {
						case 0:
							if h.do("DELETE", "/api/v1/chats/"+a.Chat+"/queue/"+id, "").Code == 200 {
								mu.Lock()
								back[id]++
								mu.Unlock()
							}
						case 1:
							h.do("POST", "/api/v1/chats/"+a.Chat+"/queue/"+id+"/tell", "")
						case 2:
							if v := h.view(a.Chat); v.Run != "" {
								h.do("POST", "/api/v1/chats/runs/"+v.Run+"/stop", "")
							}
						}
						time.Sleep(time.Duration(rng.Intn(6)) * time.Millisecond)
					}
				})
			}
			wg.Wait()
			soon(t, "没有都答完", func() bool { v := h.view(a.Chat); return v.Run == "" && len(v.Chat.Queue) == 0 })
			close(stop)
			bg.Wait()

			sent, told, in := map[string]int{}, map[string]int{}, map[string]int{}
			f.mu.Lock()
			for _, x := range f.inputs {
				sent[x]++
			}
			for _, x := range f.tells {
				told[x]++
			}
			f.mu.Unlock()
			for _, m := range h.view(a.Chat).Chat.Messages {
				in[m.ID]++
			}
			for w := range writers {
				for i := range each {
					id := name(w, i)
					if in[id]+back[id] != 1 || sent[id]+back[id] > 1 || sent[id]+told[id]+back[id] == 0 {
						t.Errorf("%s：发了 %d、告诉了 %d、撤回 %d、记录里 %d", id, sent[id], told[id], back[id], in[id])
					}
				}
			}
		})
	}
}

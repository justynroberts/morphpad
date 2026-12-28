package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	_ "image/png"
	"log"
	"os"
	"path/filepath"
	"sync"
)

// padIconSlots is how many icons the firmware caches (MAX_ICONS, minus headroom).
const padIconSlots = 56

// iconStore turns PNGs into the 1-bit masks the pad draws. The pad tints the
// mask itself, so one PNG works on any tile colour and in both themes.
type iconStore struct {
	dir   string
	mu    sync.Mutex
	cache map[string][]byte // "name@size" -> ready-to-send icon message, nil if unusable
}

func newIconStore(dir string) *iconStore {
	return &iconStore{dir: dir, cache: map[string][]byte{}}
}

func (s *iconStore) message(name string, size int) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := fmt.Sprintf("%s@%d", name, size)
	if m, ok := s.cache[key]; ok {
		return m
	}
	var msg []byte
	f, err := os.Open(filepath.Join(s.dir, name+".png"))
	if err == nil {
		defer f.Close()
		var img image.Image
		if img, _, err = image.Decode(f); err == nil {
			msg, _ = json.Marshal(map[string]any{
				"t": "icon", "n": name, "w": size, "h": size,
				"d": base64.StdEncoding.EncodeToString(iconMask(img, size)),
			})
		}
	}
	if err != nil {
		log.Printf("icon %q: %v (key will show without it)", name, err)
	}
	s.cache[key] = msg
	return msg
}

// iconMask box-filters the image's alpha down to size x size and thresholds
// it. Rows are byte padded, most significant bit first.
func iconMask(img image.Image, size int) []byte {
	b := img.Bounds()
	stride := (size + 7) / 8
	out := make([]byte, stride*size)
	for y := 0; y < size; y++ {
		y0, y1 := b.Min.Y+y*b.Dy()/size, b.Min.Y+(y+1)*b.Dy()/size
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < size; x++ {
			x0, x1 := b.Min.X+x*b.Dx()/size, b.Min.X+(x+1)*b.Dx()/size
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sum, n uint64
			for py := y0; py < y1; py++ {
				for px := x0; px < x1; px++ {
					_, _, _, a := img.At(px, py).RGBA()
					sum += uint64(a)
					n++
				}
			}
			if sum/n >= 0x7fff {
				out[y*stride+x/8] |= 0x80 >> (x % 8)
			}
		}
	}
	return out
}

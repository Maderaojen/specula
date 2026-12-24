package preview

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Maderaojen/specula/deps"
)

// With the real ffprobe: it reads a file, and nothing from the network.
func TestMedia(t *testing.T) {
	if !deps.Have("ffprobe") {
		t.Skip("ffprobe is not installed")
	}
	wav := append([]byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00"), 0x40, 0x1F, 0, 0, 0x40, 0x1F, 0, 0, 1, 0, 8, 0)
	wav = append(binary.LittleEndian.AppendUint32(append(wav, "data"...), 16000), make([]byte, 16000)...)
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	if r := open(t, write(t, "a.wav", wav)); !strings.Contains(strings.Join(r.Info, "\n"), "\t2s") {
		t.Errorf("a sound of 2 seconds: %+v", r)
	}

	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
	defer srv.Close()
	for _, list := range []string{
		"#EXTM3U\n#EXT-X-TARGETDURATION:5\n#EXTINF:5,\n" + srv.URL + "/a.ts\n#EXT-X-ENDLIST\n",
		"ffconcat version 1.0\nfile '" + srv.URL + "/a.ts'\n",
	} {
		open(t, write(t, "a.wmv", []byte(list)))
	}
	if n := asked.Load(); n > 0 {
		t.Errorf("asked the network %d times", n)
	}
}

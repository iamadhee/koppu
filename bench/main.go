// Bench measures the speed of a Koppu server from a client.
//
//	go run ./bench -url http://server:8080 -dir /Files/Uploads -list /Files/Many -get /Files/Movies/film.mkv
//
// It uploads a file with random data, compares it, and deletes it permanently.
// The login of the server must be off (KOPPU_AUTH=none). Use a test server.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/cespare/xxhash/v2"
)

var base *string

func main() {
	log.SetFlags(0)
	base = flag.String("url", "http://127.0.0.1:8080", "address of the server")
	dir := flag.String("dir", "/Files", "folder for the upload test")
	list := flag.String("list", "", "folder for the list test")
	get := flag.String("get", "", "large file for the download test")
	mb := flag.Int64("mb", 200, "size of the upload and download tests")
	flag.Parse()

	if *list != "" {
		times("open a folder", 30, "/api/list?p="+url.QueryEscape(*list))
	}
	times("search", 30, "/api/search?q=file+99")
	if *get != "" {
		n := *mb * 1e6
		rate("download", n, func() { download(*get, n) })
		times("start in the middle of the file", 20, esc(*get), "Range", "bytes=3000000000-3000065535")
	}
	upload(*dir, *mb*1e6)
}

func esc(p string) string { return "/raw" + (&url.URL{Path: p}).EscapedPath() }

func do(method, path string, body []byte, head ...string) []byte {
	req, err := http.NewRequest(method, *base+path, bytes.NewReader(body))
	if err != nil {
		log.Fatal(err)
	}
	if method == "POST" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(head); i += 2 {
		req.Header.Set(head[i], head[i+1])
	}
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Fatal(err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil || r.StatusCode >= 300 {
		log.Fatalf("%s %s: %s %s %v", method, path, r.Status, b[:min(len(b), 300)], err)
	}
	return b
}

func times(name string, n int, path string, head ...string) {
	do("GET", path, nil, head...)
	t := make([]time.Duration, n)
	for i := range t {
		s := time.Now()
		do("GET", path, nil, head...)
		t[i] = time.Since(s)
	}
	slices.Sort(t)
	fmt.Printf("%-34s median %v, slowest %v\n", name, t[n/2].Round(10*time.Microsecond), t[n-1].Round(10*time.Microsecond))
}

func rate(name string, n int64, f func()) {
	s := time.Now()
	f()
	fmt.Printf("%-34s %.1f MB/s\n", name, float64(n)/1e6/time.Since(s).Seconds())
}

func download(p string, n int64) {
	req, _ := http.NewRequest("GET", *base+esc(p), nil)
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", n-1))
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Fatal(err)
	}
	defer r.Body.Close()
	if got, err := io.CopyBuffer(struct{ io.Writer }{io.Discard}, r.Body, make([]byte, 1<<20)); err != nil || got != n {
		log.Fatalf("download: %d of %d bytes, %v", got, n, err)
	}
}

func upload(dir string, n int64) {
	data := make([]byte, n)
	rand.Read(data)
	name := fmt.Sprintf("bench-%d.bin", time.Now().UnixNano())
	body, _ := json.Marshal(map[string]any{"dir": dir, "name": name, "size": n, "mtime": time.Now().UnixMilli()})
	var up struct {
		ID   string `json:"id"`
		Part int64  `json:"part"`
	}
	rate("upload, 4 parts at a time", n, func() {
		if err := json.Unmarshal(do("POST", "/api/uploads", body), &up); err != nil || up.ID == "" {
			log.Fatal("upload: the answer has no id ", err)
		}
		next := make(chan int64)
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for i := range next {
					b := data[i*up.Part : min(n, (i+1)*up.Part)]
					do("PUT", fmt.Sprintf("/api/uploads/%s/%d", up.ID, i), b, "X-Koppu-Hash", fmt.Sprintf("%016x", xxhash.Sum64(b)))
				}
			})
		}
		for i := int64(0); i*up.Part < n; i++ {
			next <- i
		}
		close(next)
		wg.Wait()
		do("POST", "/api/uploads/"+up.ID, nil)
	})
	p := strings.TrimSuffix(dir, "/") + "/" + name
	if !bytes.Equal(do("GET", esc(p), nil), data) {
		log.Fatal("upload: the file on the server is different")
	}
	fmt.Println("the uploaded file is correct")
	body, _ = json.Marshal(map[string]any{"paths": []string{p}})
	var t struct {
		IDs []string `json:"ids"`
	}
	json.Unmarshal(do("POST", "/api/trash", body), &t)
	body, _ = json.Marshal(map[string]any{"ids": t.IDs})
	do("POST", "/api/trash/purge", body)
}

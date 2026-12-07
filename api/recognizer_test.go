package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testJob = "0123456789abcdef0123456789abcdef"

func TestAsyncImportFromSharedService(t *testing.T) {
	const source = "%PDF-1.5\nfixture"
	const jobPath = "/scores/v1/jobs/" + testJob
	up := http.NewServeMux()
	up.HandleFunc("POST /scores/v1/jobs", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("format") != "musicxml" {
			t.Error("expected MusicXML-only job")
		}
		p, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		defer p.Close()
		raw, err := io.ReadAll(p)
		if err != nil || string(raw) != source {
			t.Error("wrong submitted file", err)
		}
		w.WriteHeader(202)
		fmt.Fprintf(w, `{"id":%q,"status":"queued"}`, testJob)
	})
	state := "processing"
	up.HandleFunc("GET "+jobPath, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"id":%q,"status":%q,"files":[{"format":"musicxml","name":"score-01.musicxml"},{"format":"midi","name":"score-01.mid"},{"format":"musicxml","name":"score-02.musicxml"}],"warning":"Сверьте ритм."}`, testJob, state)
	})
	for _, name := range []string{"score-01.musicxml", "score-02.musicxml"} {
		up.HandleFunc("GET "+jobPath+"/files/"+name, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, exampleScore) })
	}
	server := httptest.NewServer(up)
	defer server.Close()
	c, err := newRecognizer(server.URL + "/scores/")
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	p, err := form.CreateFormFile("file", "Партия.pdf")
	if err != nil {
		t.Fatal(err)
	}
	io.WriteString(p, source)
	form.Close()
	req := httptest.NewRequest("POST", "/api/scores?async=1", &b)
	req.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()
	c.upload(w, req)
	var accepted struct {
		ID, Title string
		URL       string `json:"status_url"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &accepted); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(source))
	if w.Code != 202 || accepted.ID != fmt.Sprintf("%x", hash[:12]) || accepted.Title != "Партия" || accepted.URL != "/api/score-jobs/"+testJob {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	poll := httptest.NewRequest("GET", accepted.URL, nil)
	poll.SetPathValue("id", testJob)
	w = httptest.NewRecorder()
	c.poll(w, poll)
	if w.Code != 202 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	state = "done"
	w = httptest.NewRecorder()
	c.poll(w, poll)
	var s Score
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || s.Duration != 6 || len(s.Parts) != 1 || len(s.Parts[0].Notes) != 6 || s.Parts[0].Notes[2].Voice != "2" || len(s.Warnings) != 1 || s.Source != "Ноты" {
		t.Fatalf("%d %+v", w.Code, s)
	}
}

func TestUpstreamErrorsAndUploadLimit(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(429)
		io.WriteString(w, `{"error":"Очередь занята."}`)
	}))
	defer up.Close()
	c, err := newRecognizer(up.URL)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.submit(context.Background(), strings.NewReader("image"), ".jpg")
	w := httptest.NewRecorder()
	writeImportError(w, err)
	if w.Code != 429 || w.Header().Get("Retry-After") != "30" {
		t.Fatalf("%d: %s", w.Code, w.Body)
	}
	if _, err = c.submit(context.Background(), bytes.NewReader(make([]byte, maxUpload+1)), ".pdf"); err != errFileSize {
		t.Fatal(err)
	}
}

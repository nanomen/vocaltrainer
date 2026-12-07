package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"

	"path/filepath"

	"strings"
	"time"
)

//go:embed demos.json
var demos []byte

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
func fail(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

const maxUpload = 12 << 20

var errFileSize = errors.New("Размер файла превышает 12 МБ.")

func uploadedFile(r *http.Request) (*multipart.Part, error) {
	fields, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	for {
		p, err := fields.NextPart()
		if err != nil {
			return nil, err
		}
		if p.FormName() == "file" && p.FileName() != "" {
			return p, nil
		}
		if err = p.Close(); err != nil {
			return nil, err
		}
	}
}

func (c *recognizer) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+(128<<10))
	file, err := uploadedFile(r)
	if err != nil {
		fail(w, 400, "Выберите файл с нотами размером до 12 МБ.")
		return
	}
	defer file.Close()
	name := file.FileName()
	ext := strings.ToLower(filepath.Ext(name))
	hash := sha256.New()
	data := io.TeeReader(file, hash)
	title := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	var s Score
	switch ext {
	case ".mid", ".midi":
		var raw []byte
		raw, err = io.ReadAll(io.LimitReader(data, maxUpload+1))
		if err == nil {
			if len(raw) > maxUpload {
				err = errFileSize
			} else {
				s, err = parseMIDI(raw)
			}
		}
		s.Source = "MIDI"
	case ".pdf", ".jpg", ".jpeg", ".png":
		buffered := bufio.NewReader(data)
		header, _ := buffered.Peek(512)
		kind := http.DetectContentType(header)
		valid := (ext == ".pdf" && strings.HasPrefix(string(header), "%PDF-")) ||
			(ext == ".png" && kind == "image/png") || ((ext == ".jpg" || ext == ".jpeg") && kind == "image/jpeg")
		if !valid {
			fail(w, 400, "Формат файла не соответствует PDF, JPEG или PNG.")
			return
		}
		jobID, submitErr := c.submit(r.Context(), buffered, ext)
		if submitErr != nil {
			writeImportError(w, submitErr)
			return
		}
		if r.URL.Query().Get("async") == "1" {
			statusURL := "/api/score-jobs/" + jobID
			w.Header().Set("Location", statusURL)
			w.Header().Set("Retry-After", "2")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			json.NewEncoder(w).Encode(map[string]string{"status_url": statusURL, "id": fmt.Sprintf("%x", hash.Sum(nil)[:12]), "title": title})
			return
		}
		// Older clients wait for a completed score in a single request.
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Hour+15*time.Minute)
		defer cancel()
		s, err = c.wait(ctx, jobID)
		s.Source = "Ноты"
	default:
		fail(w, 415, "Поддерживаются MIDI, PDF, JPG и PNG.")
		return
	}
	if err != nil {
		writeImportError(w, err)
		return
	}
	s.ID = fmt.Sprintf("%x", hash.Sum(nil)[:12])
	s.Title = title
	s.Composer = "Загруженная партитура"
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s)
}
func main() {
	c, err := newRecognizer(os.Getenv("TOMUSICSCORE_URL"))
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/demos", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(demos)
	})
	mux.HandleFunc("POST /api/scores", c.upload)
	mux.HandleFunc("GET /api/score-jobs/{id}", c.poll)
	mux.Handle("/", http.FileServer(http.Dir("web/dist")))
	addr := "0.0.0.0:" + env("PORT", "3000")
	log.Printf("vocaltrainer слушает %s", addr)
	log.Fatal((&http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}).ListenAndServe())
}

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
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

//go:embed demos.json
var demos []byte
var omrSlot = make(chan struct{}, 1)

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

func recognize(ctx context.Context, data io.Reader, ext string) (Score, error) {
	var empty Score
	engine, err := exec.LookPath(env("AUDIVERIS_BIN", "Audiveris"))
	if err != nil {
		return empty, errors.New("Сервис распознавания нот не настроен. Можно загрузить MIDI.")
	}
	dir, err := os.MkdirTemp("", "vocaltrainer-score-")
	if err != nil {
		return empty, err
	}
	defer os.RemoveAll(dir)
	src := filepath.Join(dir, "score"+ext)
	f, err := os.Create(src)
	if err != nil {
		return empty, err
	}
	n, err := io.Copy(f, io.LimitReader(data, maxUpload+1))
	closeErr := f.Close()
	if err != nil {
		return empty, err
	}
	if closeErr != nil {
		return empty, closeErr
	}
	if n > maxUpload {
		return empty, errFileSize
	}

	cmd := exec.CommandContext(ctx, engine, "-batch", "-swap", "-export", "-output", dir, "--", src)
	cmd.WaitDelay = 3 * time.Second
	const defaults = "-Xms32m -Xmx768m -XX:ActiveProcessorCount=2 -XX:+UseSerialGC"
	cmd.Env = append(os.Environ(), "_JAVA_OPTIONS="+env("VOCALTRAINER_OMR_JAVA_OPTIONS", env("_JAVA_OPTIONS", defaults)), "OMP_THREAD_LIMIT="+env("OMP_THREAD_LIMIT", "2"))
	if err := cmd.Run(); err != nil {
		log.Printf("OMR: %v", err)
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	var exports []string
	err = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && (strings.HasSuffix(path, ".mxl") || strings.HasSuffix(path, ".musicxml")) {
			exports = append(exports, path)
		}
		return nil
	})
	if err != nil {
		return empty, err
	}
	if len(exports) == 0 {
		return empty, errors.New("Не удалось прочитать нотный стан. Попробуйте более чёткий скан печатных нот.")
	}
	score, err := readExports(ctx, exports)
	if err != nil && !errors.Is(err, errLargeScore) && ctx.Err() == nil {
		log.Printf("MusicXML: %v", err)
		return empty, errNotation
	}
	return score, err
}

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

func upload(w http.ResponseWriter, r *http.Request) {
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
		select {
		case omrSlot <- struct{}{}:
			defer func() { <-omrSlot }()
		default:
			fail(w, 429, "Сервис распознаёт другую партитуру. Попробуйте чуть позже.")
			return
		}
		buffered := bufio.NewReader(data)
		header, _ := buffered.Peek(512)
		kind := http.DetectContentType(header)
		if kind != "image/jpeg" && kind != "image/png" && !(ext == ".pdf" && strings.HasPrefix(string(header), "%PDF-")) {
			fail(w, 400, "Формат файла не соответствует PDF, JPEG или PNG.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Minute)
		defer cancel()
		s, err = recognize(ctx, buffered, ext)
		if ctx.Err() != nil {
			fail(w, 408, "Распознавание заняло слишком долго. Загрузите одну страницу.")
			return
		}
		s.Source = "Ноты"
	default:
		fail(w, 415, "Поддерживаются MIDI, PDF, JPG и PNG.")
		return
	}
	if err != nil {
		var bodyLimit *http.MaxBytesError
		if errors.Is(err, errFileSize) || errors.As(err, &bodyLimit) {
			fail(w, 413, errFileSize.Error())
		} else {
			fail(w, 422, err.Error())
		}
		return
	}
	s.ID = fmt.Sprintf("%x", hash.Sum(nil)[:12])
	s.Title = strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	s.Composer = "Загруженная партитура"
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s)
}
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/demos", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(demos)
	})
	mux.HandleFunc("POST /api/scores", upload)
	mux.Handle("/", http.FileServer(http.Dir("web/dist")))
	addr := "0.0.0.0:" + env("PORT", "3000")
	log.Printf("vocaltrainer слушает %s", addr)
	log.Fatal((&http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}).ListenAndServe())
}

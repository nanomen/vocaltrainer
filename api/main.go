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
	"regexp"
	"runtime/debug"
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

	input := photoInput{path: src}
	if ext != ".pdf" {
		input, err = preparePhoto(ctx, src, dir)
		if err != nil {
			return empty, err
		}
		// Release decoded pixels before the JVM starts in the same container.
		debug.FreeOSMemory()
	}
	score, err := transcribe(ctx, engine, input.path, filepath.Join(dir, "export"), input.smallStaff)
	if errors.Is(err, errNoStaves) && input.grayscale != "" && ctx.Err() == nil {
		// A global threshold can break a faint staff line. Let Audiveris
		// use its adaptive filter on the preserved grayscale page.
		score, err = transcribe(ctx, engine, input.grayscale, filepath.Join(dir, "retry"), input.smallStaff)
	}
	return score, err
}

var errNoStaves = errors.New("Не удалось прочитать нотный стан. Попробуйте более чёткий скан печатных нот.")

func transcribe(ctx context.Context, engine, src, dir string, smallStaff bool) (Score, error) {
	var empty Score
	if err := os.Mkdir(dir, 0700); err != nil {
		return empty, err
	}
	args := []string{"-batch", "-swap", "-transcribe", "-export"}
	if smallStaff {
		// Keep a note's augmentation dot from also lengthening a nearby
		// rest in a second voice on an enlarged staff.
		args = append(args, "-constant", "org.audiveris.omr.sig.relation.AugmentationRelation.restHeightRatio=0.25")
	}
	cmd := exec.CommandContext(ctx, engine, append(args, "-output", dir, "--", src)...)
	cmd.WaitDelay = 3 * time.Second
	const defaults = "-Xms32m -Xmx768m -XX:ActiveProcessorCount=2 -XX:+UseSerialGC"
	cmd.Env = append(os.Environ(), "_JAVA_OPTIONS="+env("VOCALTRAINER_OMR_JAVA_OPTIONS", env("_JAVA_OPTIONS", defaults)), "OMP_THREAD_LIMIT="+env("OMP_THREAD_LIMIT", "2"))
	runErr := cmd.Run()
	if runErr != nil {
		log.Printf("OMR: %v", runErr)
	}
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	var exports, logs []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(path, ".log") {
			logs = append(logs, path)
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
		return empty, errNoStaves
	}
	score, err := readExports(ctx, exports)
	if err != nil && !errors.Is(err, errLargeScore) && ctx.Err() == nil {
		log.Printf("MusicXML: %v", err)
		return empty, errNotation
	}
	if err == nil {
		if smallStaff {
			score.Warnings = append(score.Warnings, "На снимке мелкий нотный стан. Сверьте высоту нот и знаки альтерации с оригиналом.")
		}
		if bars := uncertainBars(logs); len(bars) > 0 {
			score.Warnings = append(score.Warnings, "Проверьте ноты и паузы в тактах "+strings.Join(bars, ", ")+". Распознаватель обнаружил расхождения в ритме.")
		}
		if runErr != nil {
			score.Warnings = append(score.Warnings, "Обработка прервалась. В распознанной партии могут отсутствовать фрагменты.")
		}
	}
	return score, err
}

var badRhythm = regexp.MustCompile(`MeasureStack#([0-9]+) no correct rhythm`)

func uncertainBars(logs []string) []string {
	var bars []string
	seen := map[string]bool{}
	for _, path := range logs {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			m := badRhythm.FindStringSubmatch(scanner.Text())
			if m != nil && !seen[m[1]] {
				if len(bars) == 12 {
					f.Close()
					return append(bars, "…")
				}
				seen[m[1]] = true
				bars = append(bars, m[1])
			}
		}
		f.Close()
	}
	return bars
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
		valid := (ext == ".pdf" && strings.HasPrefix(string(header), "%PDF-")) ||
			(ext == ".png" && kind == "image/png") || ((ext == ".jpg" || ext == ".jpeg") && kind == "image/jpeg")
		if !valid {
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

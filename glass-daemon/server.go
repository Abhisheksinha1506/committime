package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/errwrap"
)

var CheckVersionURL = "https://s3-eu-west-1.amazonaws.com/timeglass/version/VERSION?dversion=" + Version

type Server struct {
	mu                sync.RWMutex
	keeper            *Keeper
	httpb             string
	listener          net.Listener
	mostRecentVersion string

	*http.Server
}

func (s *Server) timersDelete(w http.ResponseWriter, r *http.Request) {
	err := r.ParseForm()
	if err != nil {
		s.Respond(w, err)
		return
	}

	if dirs, ok := r.Form["dir"]; !ok {
		s.Respond(w, fmt.Errorf("dir parameter is mandatory"))
		return
	} else {
		for _, dir := range dirs {
			err := s.keeper.Remove(dir)
			if err != nil {
				s.Respond(w, errwrap.Wrapf("Failed to remove timer: {{err}}", err))
				return
			}
		}
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) timersCreate(w http.ResponseWriter, r *http.Request) {
	err := r.ParseForm()
	if err != nil {
		s.Respond(w, err)
		return
	}

	source := r.Form.Get("source")
	if dirs, ok := r.Form["dir"]; !ok {
		s.Respond(w, fmt.Errorf("dir parameter is mandatory"))
		return
	} else {
		for _, dir := range dirs {
			t, err := NewTimer(dir)
			if err != nil {
				s.Respond(w, errwrap.Wrapf("Failed to create new timer: {{err}}", err))
				return
			}
			if source != "" {
				t.SetSource(source)
			}

			err = s.keeper.Add(t)
			if err != nil {
				s.Respond(w, errwrap.Wrapf("Failed to add new timer to keeper: {{err}}", err))
				return
			}
			if source != "" {
				if existing, err := s.keeper.Get(dir); err == nil {
					existing.SetSource(source)
				}
			}
		}
	}

	w.WriteHeader(http.StatusCreated)
}

func (s *Server) timersAdd(w http.ResponseWriter, r *http.Request) {
	err := r.ParseForm()
	if err != nil {
		s.Respond(w, err)
		return
	}

	source := NormalizeSource(r.Form.Get("source"))
	durStr := r.Form.Get("duration")
	var dur time.Duration
	if durStr != "" {
		dur, err = time.ParseDuration(durStr)
		if err != nil {
			s.Respond(w, errwrap.Wrapf(fmt.Sprintf("Invalid duration '%s': {{err}}", durStr), err))
			return
		}
	}

	timers := []*Timer{}
	if dirs, ok := r.Form["dir"]; !ok {
		s.Respond(w, fmt.Errorf("dir parameter is mandatory"))
		return
	} else {
		for _, dir := range dirs {
			t, err := s.keeper.Get(dir)
			if err != nil {
				s.Respond(w, errwrap.Wrapf("Failed to get timer: {{err}}", err))
				return
			}
			if durStr != "" {
				t.AddTime(dur, source)
			} else {
				t.SetSource(source)
				t.Unpause()
			}
			timers = append(timers, t)
		}
	}

	s.Respond(w, timers)
}

func (s *Server) timersPause(w http.ResponseWriter, r *http.Request) {
	err := r.ParseForm()
	if err != nil {
		s.Respond(w, err)
		return
	}

	if dirs, ok := r.Form["dir"]; !ok {
		s.Respond(w, fmt.Errorf("dir parameter is mandatory"))
		return
	} else {
		for _, dir := range dirs {
			t, err := s.keeper.Get(dir)
			if err != nil {
				s.Respond(w, errwrap.Wrapf("Failed get timer: {{err}}", err))
				return
			}

			t.Pause()
		}
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) timersReset(w http.ResponseWriter, r *http.Request) {
	err := r.ParseForm()
	if err != nil {
		s.Respond(w, err)
		return
	}

	if dirs, ok := r.Form["dir"]; !ok {
		s.Respond(w, fmt.Errorf("dir parameter is mandatory"))
		return
	} else {
		for _, dir := range dirs {
			t, err := s.keeper.Get(dir)
			if err != nil {
				s.Respond(w, errwrap.Wrapf("Failed get timer: {{err}}", err))
				return
			}

			t.Reset()
		}
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) timersInfo(w http.ResponseWriter, r *http.Request) {
	err := r.ParseForm()
	if err != nil {
		s.Respond(w, err)
		return
	}

	timers := []*Timer{}
	if dirs, ok := r.Form["dir"]; !ok {
		s.Respond(w, fmt.Errorf("dir parameter is mandatory"))
		return
	} else {
		for _, dir := range dirs {
			t, err := s.keeper.Get(dir)
			if err != nil {
				s.Respond(w, errwrap.Wrapf("Failed to get timer: {{err}}", err))
				return
			}

			timers = append(timers, t)
		}
	}

	s.Respond(w, timers)
}

func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	newest := s.mostRecentVersion
	s.mu.RUnlock()

	data := map[string]interface{}{
		"build":          Build,
		"version":        Version,
		"newest_version": newest,
		"keeper":         s.keeper,
	}

	go s.checkVersion()
	s.Respond(w, data)
}

func NewServer(httpb string, keeper *Keeper) (*Server, error) {
	l, err := net.Listen("tcp", httpb)
	if err != nil {
		return nil, errwrap.Wrapf(fmt.Sprintf("Failed to create listener on '%s': {{err}}", httpb), err)
	}

	mux := http.NewServeMux()
	s := &Server{
		keeper:   keeper,
		httpb:    httpb,
		listener: l,

		Server: &http.Server{Handler: mux},
	}

	mux.HandleFunc("/api/", s.api)
	mux.HandleFunc("/api/timers.create", s.timersCreate)
	mux.HandleFunc("/api/timers.add", s.timersAdd)
	mux.HandleFunc("/api/timers.pause", s.timersPause)
	mux.HandleFunc("/api/timers.delete", s.timersDelete)
	mux.HandleFunc("/api/timers.reset", s.timersReset)
	mux.HandleFunc("/api/timers.info", s.timersInfo)
	return s, nil
}

func (s *Server) Addr() string {
	return s.listener.Addr().String()
}

func (s *Server) Stop() error {
	return s.listener.Close()
}

func (s *Server) Start() error {
	log.Printf("Started server on %s", s.Addr())
	defer func() {
		log.Printf("Stopped server on %s", s.Addr())
	}()

	return s.Server.Serve(s.listener)
}

func (s *Server) Respond(w http.ResponseWriter, data interface{}) {
	var err error

	enc := json.NewEncoder(w)
	if derr, ok := data.(error); !ok {
		err = enc.Encode(data)
	} else {
		err = derr
	}

	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		enc.Encode(map[string]string{
			"error": err.Error(),
		})
	}
}

func (s *Server) checkVersion() {
	resp, err := http.Get(CheckVersionURL)
	if err == nil {
		defer resp.Body.Close()
		buff := bytes.NewBuffer(nil)
		_, err = io.Copy(buff, resp.Body)
		if err != nil {
			log.Printf("Failed to read response body for version check: %s", err)
		} else {
			s.mu.Lock()
			s.mostRecentVersion = strings.TrimSpace(buff.String())
			s.mu.Unlock()
		}
	}
}

package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"
)

//go:embed interface_text.js
var interfaceTextJS []byte

//go:embed interface_text_catalog.json
var interfaceTextCatalog []byte

const maxInterfaceTextBytes = 4 << 20

type interfaceTextRule struct {
	Scope       string `json:"scope"`
	Source      string `json:"source"`
	Replacement string `json:"replacement"`
	Template    bool   `json:"template,omitempty"`
	Position    string `json:"position,omitempty"`
}

type interfaceTextConfig struct {
	Schema int                 `json:"schema"`
	Rules  []interfaceTextRule `json:"rules"`
}

type interfaceTextStore struct {
	mu   sync.Mutex
	path string
}

var interfaceTextSlot = regexp.MustCompile(`\{[1-9][0-9]?\}`)
var interfaceTextPosition = regexp.MustCompile(`^[ -~]{1,512}$`)

func decodeInterfaceText(r io.Reader) (interfaceTextConfig, error) {
	var config interfaceTextConfig
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	if err := d.Decode(&config); err != nil {
		return config, fmt.Errorf("界面文字配置不是有效的 JSON")
	}
	if err := d.Decode(new(any)); err != io.EOF || config.Schema != 1 || config.Rules == nil || len(config.Rules) > 4096 {
		return config, fmt.Errorf("界面文字配置的格式或条目数无效")
	}
	seen := make(map[[4]string]bool, len(config.Rules))
	for i, rule := range config.Rules {
		switch rule.Scope {
		case "all", "shared", "time", "box", "qc", "runs", "crop", "continuous", "editor":
		default:
			return config, fmt.Errorf("第 %d 条文字的页面范围无效", i+1)
		}
		if rule.Source == "" || strings.TrimSpace(rule.Source) != rule.Source || utf8.RuneCountInString(rule.Source) > 12000 || utf8.RuneCountInString(rule.Replacement) > 12000 {
			return config, fmt.Errorf("第 %d 条文字为空或超过长度限制", i+1)
		}
		if rule.Position != "" && (rule.Scope == "all" || rule.Template || !interfaceTextPosition.MatchString(rule.Position)) {
			return config, fmt.Errorf("第 %d 条文字的原位设置无效", i+1)
		}
		key := [4]string{rule.Scope, rule.Source, fmt.Sprint(rule.Template), rule.Position}
		if seen[key] {
			return config, fmt.Errorf("第 %d 条界面文字重复", i+1)
		}
		seen[key] = true
		if rule.Template && !validInterfaceTextTemplate(rule) {
			return config, fmt.Errorf("第 %d 条动态文字的占位符无效", i+1)
		}
	}
	return config, nil
}

func validInterfaceTextTemplate(rule interfaceTextRule) bool {
	slots := interfaceTextSlot.FindAllStringIndex(rule.Source, -1)
	if len(slots) == 0 || len(slots) > 24 || utf8.RuneCountInString(strings.TrimSpace(interfaceTextSlot.ReplaceAllString(rule.Source, ""))) < 2 {
		return false
	}
	seen := make(map[string]bool, len(slots))
	for i, pos := range slots {
		token := rule.Source[pos[0]:pos[1]]
		if seen[token] || i > 0 && slots[i-1][1] == pos[0] {
			return false
		}
		seen[token] = true
	}
	for _, token := range interfaceTextSlot.FindAllString(rule.Replacement, -1) {
		if !seen[token] {
			return false
		}
	}
	return true
}

func (s *interfaceTextStore) configPath() (string, error) {
	if s.path != "" {
		return s.path, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "TSETimePlot", "interface-text.json"), nil
}

func (s *interfaceTextStore) load() (interfaceTextConfig, error) {
	empty := interfaceTextConfig{Schema: 1, Rules: []interfaceTextRule{}}
	path, err := s.configPath()
	if err != nil {
		return empty, err
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || info.Size() > maxInterfaceTextBytes {
		return empty, fmt.Errorf("无法读取界面文字配置或配置超过 4 MB")
	}
	return decodeInterfaceText(io.LimitReader(f, maxInterfaceTextBytes))
}

func (s *interfaceTextStore) save(config interfaceTextConfig) error {
	path, err := s.configPath()
	if err != nil {
		return err
	}
	data, err := json.Marshal(config)
	if err != nil {
		return err
	}
	if len(data) > maxInterfaceTextBytes {
		return fmt.Errorf("界面文字配置超过 4 MB")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return writeFileAtomically(path, ".interface-text-*.json", data)
}

func (s *interfaceTextStore) handle(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.Method {
	case http.MethodGet:
		config, err := s.load()
		if err != nil {
			fail(w, fmt.Errorf("无法读取已保存的界面文字配置：%w", err))
			return
		}
		jsonReply(w, config)
	case http.MethodPost:
		if contentType := strings.SplitN(r.Header.Get("Content-Type"), ";", 2)[0]; contentType != "application/json" {
			fail(w, fmt.Errorf("界面文字配置须以 JSON 保存"))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxInterfaceTextBytes)
		config, err := decodeInterfaceText(r.Body)
		if err == nil {
			if saveErr := s.save(config); saveErr != nil {
				err = fmt.Errorf("无法保存界面文字配置：%w", saveErr)
			}
		}
		if err != nil {
			fail(w, err)
			return
		}
		jsonReply(w, config)
	default:
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

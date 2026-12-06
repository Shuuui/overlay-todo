package main

// 数据模型与配置持久化。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Task struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
	// DoneAt 是完成时间（Unix 秒）。只用来决定「最近划掉的三条」是哪些，
	// 这样即使回头往上补划，删除线也总是跟着最新完成的那几条走。
	DoneAt int64 `json:"doneAt,omitempty"`
}

type Config struct {
	// 窗口
	X       int     `json:"x"`
	Y       int     `json:"y"`
	Opacity float64 `json:"opacity"` // 0.2 ~ 1.0
	Scale   float64 `json:"scale"`   // 0.75 ~ 2.0
	Width   int     `json:"width"`   // 面板宽度（逻辑像素）
	// PanelHeight 是面板固定高度（逻辑像素）；任务超出时出现滚动条。
	PanelHeight int  `json:"panelHeight"`
	Topmost     bool `json:"topmost"`
	ShowHeader  bool `json:"showHeader"`
	Title       string `json:"title"`
	Level       string `json:"level"` // 标题右侧的小标签，留空则不显示
	Subtitle    string `json:"subtitle"`
	SubLevel    string `json:"subLevel"` // 副标题右侧的小标签，留空则不显示
	// 内容
	Tasks []Task `json:"tasks"`
	Dark  bool   `json:"dark"`
	Accent uint32 `json:"accent"`
	// MaxStrikes 是同时保留的删除线条数上限（0 = 不限制）。
	// 超过上限时，最早完成的那几条只保留勾选状态，不再画删除线。
	MaxStrikes int `json:"maxStrikes"`
	// 运行期
	HotkeyOpen uint32 `json:"hotkeyOpen"`
	// HotkeyStrike 是「快速划线」全局快捷键，编码为 mods<<16 | vk（0 = 未设置）。
	HotkeyStrike uint32 `json:"hotkeyStrike"`
	// HideAfterSave 为真时，设置里点「保存」后面板自动收起（只留托盘图标），
	// 不挡在游戏画面上。
	HideAfterSave bool `json:"hideAfterSave"`
}

func defaultConfig() *Config {
	return &Config{
		X:           -1,
		Y:           -1,
		Opacity:     0.92,
		Scale:       1.0,
		Width:       380,
		PanelHeight: 200,
		Topmost:     true,
		ShowHeader:  true,
		Title:       "圣堂武僧",
		Level:       "Lv.4",
		Subtitle:    "海潮地穴",
		SubLevel:    "Lv.5",
		Dark:        true,
		Accent:      0x4A9EFF,
		MaxStrikes:  3,
		HotkeyOpen:  0,
		HotkeyStrike: 0,
		HideAfterSave: true,
		Tasks: []Task{
			{Text: "开启 传送点。"},
			{Text: "前往 水声之渊 天赋点"},
			{Text: "前往 沉寂海岸。"},
		},
	}
}

type Store struct {
	mu   sync.Mutex
	path string
	cfg  *Config
}

// configPath 把配置放在 exe 同目录，做成绿色/便携版；
// 如果程序目录不可写（例如放在 Program Files），退回 %AppData%\Suspension。
func configPath() string {
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		p := filepath.Join(dir, "suspension.json")
		if _, statErr := os.Stat(p); statErr == nil {
			return p
		}
		probe := filepath.Join(dir, ".write-test")
		if f, ferr := os.OpenFile(probe, os.O_CREATE|os.O_WRONLY, 0o644); ferr == nil {
			f.Close()
			os.Remove(probe)
			return p
		}
	}
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "Suspension", "config.json")
}

func LoadStore() *Store {
	s := &Store{path: configPath(), cfg: defaultConfig()}
	data, err := os.ReadFile(s.path)
	if err == nil && len(data) > 0 {
		cfg := defaultConfig()
		if json.Unmarshal(data, cfg) == nil {
			s.cfg = cfg
		}
	}
	s.cfg.normalize()
	return s
}

func (s *Store) Path() string { return s.path }

// Reload 从磁盘重新读取配置（设置窗口跑在独立进程里，
// 它保存后由面板进程调用本方法把改动捡回来）。
func (s *Store) Reload() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	cfg := defaultConfig()
	if jerr := json.Unmarshal(data, cfg); jerr != nil {
		return jerr
	}
	cfg.normalize()
	s.mu.Lock()
	s.cfg = cfg
	s.mu.Unlock()
	return nil
}

func (c *Config) normalize() {
	if c.Opacity < 0.15 {
		c.Opacity = 0.15
	}
	if c.Opacity > 1 {
		c.Opacity = 1
	}
	if c.Scale < 0.7 {
		c.Scale = 0.7
	}
	if c.Scale > 2.2 {
		c.Scale = 2.2
	}
	if c.Width < 240 {
		c.Width = 240
	}
	if c.Width > 900 {
		c.Width = 900
	}
	if c.PanelHeight < 90 {
		c.PanelHeight = 90
	}
	if c.PanelHeight > 1200 {
		c.PanelHeight = 1200
	}
	if c.MaxStrikes < 0 {
		c.MaxStrikes = 0
	}
	if c.MaxStrikes > 20 {
		c.MaxStrikes = 20
	}
	if c.Accent == 0 {
		c.Accent = 0x4A9EFF
	}
	for i := range c.Tasks {
		c.Tasks[i].Text = strings.TrimRight(c.Tasks[i].Text, "\r\n")
	}
}

// strikeVisible 判断第 i 条任务此刻是否应该显示删除线。
//
// 「同时最多保留三条删除线」：只给**最近完成**的 MaxStrikes 条画删除线，
// 更早完成的只保留勾选状态。这样列表往下走时视线始终跟着最新的几条，
// 旧的不会把画面划满。
//
// 排序依据是 DoneAt（完成时间），没有记录时间的旧数据（DoneAt==0）按索引
// 顺序视作更早完成 —— 这样老配置的表现与之前一致，也不会因为用户回头
// 往上补划一条而导致别的行删除线突然消失。
func (c *Config) strikeVisible(i int) bool {
	if i < 0 || i >= len(c.Tasks) || !c.Tasks[i].Done {
		return false
	}
	if c.MaxStrikes <= 0 {
		return true
	}
	doneIdx := make([]int, 0, len(c.Tasks))
	for k := range c.Tasks {
		if c.Tasks[k].Done {
			doneIdx = append(doneIdx, k)
		}
	}
	if len(doneIdx) <= c.MaxStrikes {
		return true
	}
	sort.SliceStable(doneIdx, func(a, b int) bool {
		ta, tb := c.Tasks[doneIdx[a]].DoneAt, c.Tasks[doneIdx[b]].DoneAt
		if ta != tb {
			return ta < tb
		}
		return doneIdx[a] < doneIdx[b]
	})
	cut := len(doneIdx) - c.MaxStrikes
	for _, k := range doneIdx[:cut] {
		if k == i {
			return false
		}
	}
	return true
}

// recentStrikes 返回最近完成的至多 MaxStrikes 条任务的行索引，
// 按行序（从小到大）排列。用于「自动上翻让这几条同屏」。
func (c *Config) recentStrikes() []int {
	if c.MaxStrikes <= 0 {
		out := make([]int, 0, len(c.Tasks))
		for k := range c.Tasks {
			if c.Tasks[k].Done {
				out = append(out, k)
			}
		}
		return out
	}
	doneIdx := make([]int, 0, len(c.Tasks))
	for k := range c.Tasks {
		if c.Tasks[k].Done {
			doneIdx = append(doneIdx, k)
		}
	}
	sort.SliceStable(doneIdx, func(a, b int) bool {
		ta, tb := c.Tasks[doneIdx[a]].DoneAt, c.Tasks[doneIdx[b]].DoneAt
		if ta != tb {
			return ta < tb
		}
		return doneIdx[a] < doneIdx[b]
	})
	if len(doneIdx) > c.MaxStrikes {
		doneIdx = doneIdx[len(doneIdx)-c.MaxStrikes:]
	}
	sort.Ints(doneIdx)
	return doneIdx
}

// Get 返回配置快照（浅拷贝，Tasks 已复制）。
func (s *Store) Get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := *s.cfg
	c.Tasks = append([]Task(nil), s.cfg.Tasks...)
	return c
}

// Update 在锁内修改配置并落盘。返回保存错误（不阻塞 UI）。
func (s *Store) Update(fn func(c *Config)) error {
	s.mu.Lock()
	fn(s.cfg)
	s.cfg.normalize()
	snapshot := *s.cfg
	snapshot.Tasks = append([]Task(nil), s.cfg.Tasks...)
	s.mu.Unlock()
	return writeJSON(s.path, &snapshot)
}

var (
	saveMu    sync.Mutex
	saveTimer *time.Timer
	lastErr   error
)

// SaveAsync 合并短时间内的多次保存，避免频繁写盘。
func (s *Store) SaveAsync() {
	s.mu.Lock()
	path := s.path
	cfg := *s.cfg
	cfg.Tasks = append([]Task(nil), s.cfg.Tasks...)
	s.mu.Unlock()

	saveMu.Lock()
	defer saveMu.Unlock()
	if saveTimer != nil {
		saveTimer.Stop()
	}
	saveTimer = time.AfterFunc(350*time.Millisecond, func() {
		_ = writeJSON(path, &cfg)
	})
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

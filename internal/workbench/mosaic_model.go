package workbench

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// StripMaterial is one registered strip (and optionally its ruler segment).
// Metadata fields X0/X1 are the accurately recorded horizontal extent; the
// starting row is only known through the inclusive [YLo,YHi] candidate range
// derived from YHint + YTol (or supplied directly).
type StripMaterial struct {
	ID       string     `json:"id"`
	Label    string     `json:"label"`
	FileName string     `json:"fileName"`
	Img      GrayImage  `json:"-"`
	Ruler    *GrayImage `json:"-"`

	X0 int `json:"x0"`
	X1 int `json:"x1"`

	YHint int `json:"yHint"`
	YTol  int `json:"yTol"`
	YLo   int `json:"yLo"`
	YHi   int `json:"yHi"`

	// PinY, when non-nil, is the operator-confirmed starting row and bypasses
	// candidate ambiguity for this strip.
	PinY *int `json:"pinY,omitempty"`

	Revision  int       `json:"revision"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// EffectiveRange returns the inclusive candidate starting-row range.
func (s *StripMaterial) EffectiveRange() (int, int) {
	lo, hi := s.YLo, s.YHi
	if lo == 0 && hi == 0 {
		lo, hi = s.YHint-s.YTol, s.YHint+s.YTol
	}
	if lo < 0 {
		lo = 0
	}
	if hi < lo {
		lo, hi = hi, lo
	}
	return lo, hi
}

// StripView is the JSON-safe representation of a registered strip.
type StripView struct {
	ID          string         `json:"id"`
	Label       string         `json:"label"`
	FileName    string         `json:"fileName"`
	Width       int            `json:"width"`
	Height      int            `json:"height"`
	Max         int            `json:"max"`
	X0          int            `json:"x0"`
	X1          int            `json:"x1"`
	YHint       int            `json:"yHint"`
	YTol        int            `json:"yTol"`
	YLo         int            `json:"yLo"`
	YHi         int            `json:"yHi"`
	PinY        *int           `json:"pinY,omitempty"`
	Revision    int            `json:"revision"`
	HasRuler    bool           `json:"hasRuler"`
	RulerWidth  int            `json:"rulerWidth,omitempty"`
	RulerHeight int            `json:"rulerHeight,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
	Placement   *PlacementView `json:"placement,omitempty"`
}

type Region struct {
	X0     int `json:"x0"`
	Y0     int `json:"y0"`
	X1     int `json:"x1"`
	Y1     int `json:"y1"`
	Pixels int `json:"pixels"`
}

func (r Region) area() int {
	if r.X1 <= r.X0 || r.Y1 <= r.Y0 {
		return 0
	}
	return (r.X1 - r.X0) * (r.Y1 - r.Y0)
}

type PointValue struct {
	X     int    `json:"x"`
	Y     int    `json:"y"`
	Strip string `json:"stripId"`
	Label string `json:"label"`
	Value uint16 `json:"value"`
}

type ConflictPoint struct {
	X       int        `json:"x"`
	Y       int        `json:"y"`
	A       PointValue `json:"a"`
	B       PointValue `json:"b"`
	AbsDiff int        `json:"absDiff"`
}

type CandidateView struct {
	Y               int     `json:"y0"`
	Cost            float64 `json:"cost"`
	RulerCost       float64 `json:"rulerCost"`
	RulerCorr       float64 `json:"rulerCorr"`
	OverlapMismatch int     `json:"overlapMismatch"`
	OverlapPixels   int     `json:"overlapPixels"`
	Plausible       bool    `json:"plausible"`
}

type PlacementView struct {
	StripID     string          `json:"stripId"`
	Y0          int             `json:"y0"`
	State       string          `json:"state"` // unique | ambiguous | pinned | unresolved
	Candidates  []CandidateView `json:"candidates"`
	RulerOffset int             `json:"rulerOffset,omitempty"`
	Evidence    []string        `json:"evidenceStrips,omitempty"`
}

type Issue struct {
	Code       string          `json:"code"`
	Severity   string          `json:"severity"` // block | warning
	Message    string          `json:"message"`
	Strips     []string        `json:"strips,omitempty"`
	Regions    []Region        `json:"regions,omitempty"`
	Points     []ConflictPoint `json:"points,omitempty"`
	Candidates []CandidateView `json:"candidates,omitempty"`
}

type CoverageView struct {
	Width           int      `json:"width"`
	Height          int      `json:"height"`
	TotalPixels     int      `json:"totalPixels"`
	CoveredPixels   int      `json:"coveredPixels"`
	MaxMultiplicity int      `json:"maxMultiplicity"`
	Holes           []Region `json:"holes"`
}

type Report struct {
	Status          string          `json:"status"` // ready | missing | conflict | ambiguous
	GeneratedAt     time.Time       `json:"generatedAt"`
	Width           int             `json:"width"`
	Height          int             `json:"height"`
	Placements      []PlacementView `json:"placements"`
	Issues          []Issue         `json:"issues"`
	Coverage        CoverageView    `json:"coverage"`
	Conflicts       []Issue         `json:"conflicts"`
	Gaps            []Region        `json:"gaps"`
	Ambiguities     []Issue         `json:"ambiguities"`
	ReplacementGaps []Region        `json:"replacementGaps,omitempty"`
}

type Delivery struct {
	Rev       int               `json:"rev"`
	CreatedAt time.Time         `json:"createdAt"`
	Width     int               `json:"width"`
	Height    int               `json:"height"`
	Settings  devSettings       `json:"settings"`
	Clipped   [3]int            `json:"clipped"`
	Histogram [3][32]int        `json:"histogram"`
	URLs      map[string]string `json:"urls"`
	files     map[string]string
	Dir       string `json:"-"`
}

type Job struct {
	ID         string        `json:"id"`
	Status     string        `json:"status"` // running | done | error
	StartedAt  time.Time     `json:"startedAt"`
	FinishedAt time.Time     `json:"finishedAt,omitempty"`
	Error      string        `json:"error,omitempty"`
	Rev        int           `json:"rev,omitempty"`
	Done       chan struct{} `json:"-"`
}

type Event struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"`
	Message string    `json:"message"`
}

type Session struct {
	mu sync.Mutex

	ID        string    `json:"id"`
	Dir       string    `json:"-"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Demo      string    `json:"demo,omitempty"`

	Width    int         `json:"width"`
	Height   int         `json:"height"`
	Settings devSettings `json:"settings"`

	RulerRef     *GrayImage `json:"-"`
	RulerRefName string     `json:"rulerRefName,omitempty"`

	Strips     []*StripMaterial `json:"-"`
	StripOrder []string         `json:"stripOrder"`

	Report     *Report     `json:"report,omitempty"`
	Building   bool        `json:"building"`
	Job        *Job        `json:"job,omitempty"`
	Deliveries []*Delivery `json:"deliveries"`
	CurrentRev int         `json:"currentRev"`
	Events     []Event     `json:"events"`

	seq          int
	demoScenario *AcceptanceScenario `json:"-"`
}

// Store owns all mosaic sessions for one server process.
type Store struct {
	mu       sync.Mutex
	sessions map[string]*Session
	dir      string
}

func NewStore(dir string) *Store {
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "bayer-darkroom-mosaic")
	}
	_ = os.MkdirAll(dir, 0o755)
	return &Store{sessions: map[string]*Session{}, dir: dir}
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + "-" + hex.EncodeToString(b)
}

func (s *Store) Create() *Session {
	id := newID("ms")
	dir := filepath.Join(s.dir, id)
	_ = os.MkdirAll(filepath.Join(dir, "deliveries"), 0o755)
	now := time.Now()
	sess := &Session{
		ID: id, Dir: dir, CreatedAt: now, UpdatedAt: now,
		Settings: defaultSettings(),
	}
	sess.addEvent("session", "创建拼片会话")
	s.mu.Lock()
	s.sessions[id] = sess
	s.mu.Unlock()
	return sess
}

func (s *Store) Get(id string) (*Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	return sess, ok
}

func (s *Store) List() []*Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		out = append(out, sess)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func (sess *Session) addEvent(kind, msg string) {
	sess.Events = append(sess.Events, Event{At: time.Now(), Kind: kind, Message: msg})
	if len(sess.Events) > 60 {
		sess.Events = sess.Events[len(sess.Events)-60:]
	}
	sess.UpdatedAt = time.Now()
}

func (sess *Session) strip(id string) *StripMaterial {
	for _, st := range sess.Strips {
		if st.ID == id {
			return st
		}
	}
	return nil
}

func (sess *Session) nextStripID() string {
	sess.seq++
	return fmtStripID(sess.seq)
}

func fmtStripID(n int) string {
	return "strip-%02d"
}

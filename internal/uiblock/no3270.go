package uiblock

import (
	"github.com/D-Modem/go-ibmterm"
	"github.com/D-Modem/go-ibmterm/tn3270"
)

// no3270 is a terminal that is not a 3270 (a 5250) as a tn3270.DevInfo
// with none of the features of a 3270: no query replies, no graphic
// escape, no programmed symbols, no vector graphics and no IND$FILE.  The
// screens then use their text forms.
type no3270 struct{ ibmterm.Terminal }

var _ tn3270.DevInfo = no3270{}

// DefaultSize is the default screen of the terminal: 24x80 on a 5250.
func (n no3270) DefaultSize() (int, int) {
	return ibmterm.ScreenSize(ibmterm.ScreenOpts{Terminal: n.Terminal, DefaultScreen: true})
}

// Model is 0: a 5250 has no 3270 model number.
func (no3270) Model() int { return 0 }

// SupportsGE is false: no graphic escape.
func (no3270) SupportsGE() bool { return false }

// QueryReply is nil: a 5250 sends no 3270 query replies.
func (no3270) QueryReply(byte) []byte { return nil }

// QueryCodes is nil: no query replies.
func (no3270) QueryCodes() []byte { return nil }

// CellSize is 0, 0: not known.
func (no3270) CellSize() (int, int) { return 0, 0 }

// SymbolSets is nil: no programmed symbols.
func (no3270) SymbolSets() *tn3270.SymbolSets { return nil }

// SupportsVectorGraphics is false: no vector graphics.
func (no3270) SupportsVectorGraphics() bool { return false }

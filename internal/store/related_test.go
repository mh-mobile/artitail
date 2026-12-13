package store

import (
	"io"
	"slices"
	"strings"
	"testing"
)

// Related ids: of artifacts the device may touch (a bot: its own; unknown and not its own said alike), not
// itself, each once, at most MaxRelated; kept by a new version that doesn't send them, replaced by an edit.
func TestRelated(t *testing.T) {
	s := newTestStore(t)
	pub := func(id string, rel []string, d Device) (*Meta, error) {
		return s.Publish(&Meta{ID: id, Related: rel, Creator: d.Node, Bot: d.Bot, CreatedBy: "x"}, func(put func(string, io.Reader) error) error {
			return put("index.html", strings.NewReader("x"))
		})
	}
	bot := Device{"n-bot", true}
	a, _ := pub("", nil, Device{})
	b, _ := pub("", nil, bot)
	c, err := pub("", []string{a.ID, " " + b.ID, a.ID, ""}, Device{})
	if err != nil || !slices.Equal(c.Related, []string{a.ID, b.ID}) {
		t.Fatalf("%v %v", err, c.Related)
	}
	if m, _ := pub(c.ID, nil, Device{}); !slices.Equal(m.Related, c.Related) {
		t.Errorf("a new version dropped them: %v", m.Related)
	}
	_, unknown := pub("", []string{"000000000000"}, bot)
	_, notOwn := pub(b.ID, []string{a.ID}, bot)
	if unknown == nil || notOwn == nil || strings.Replace(notOwn.Error(), a.ID, "000000000000", 1) != unknown.Error() {
		t.Errorf("a bot: %v / %v", unknown, notOwn)
	}
	// The owner can't make a bot's artifact name theirs (the bot reads its related ids); theirs may name the bot's
	if _, err := s.Edit(b.ID, Device{}, nil, nil, nil, nil, &[]string{a.ID}); err == nil {
		t.Error("a bot's artifact named the owner's")
	}
	// Still the bot's once its first version is gone (a later one the owner's)
	d, _ := pub("", nil, bot)
	pub(d.ID, nil, Device{})
	if _, err := s.DeleteVersion(d.ID, 1); err != nil {
		t.Fatal(err)
	}
	_, edited := s.Edit(d.ID, Device{}, nil, nil, nil, nil, &[]string{a.ID})
	_, published := pub(d.ID, []string{a.ID}, Device{})
	if edited == nil || published == nil {
		t.Errorf("v1 deleted, a bot's artifact named the owner's: %v / %v", edited, published)
	}
	if b2, err := pub("", []string{b.ID}, bot); err != nil || !slices.Equal(b2.Related, []string{b.ID}) {
		t.Errorf("a bot's new one naming its own: %v", err)
	}
	if m, err := s.Edit(c.ID, Device{}, nil, nil, nil, nil, &[]string{c.ID, b.ID}); err != nil || !slices.Equal(m.Related, []string{b.ID}) {
		t.Errorf("edit: %v %v", err, m.Related)
	}
	if m, err := s.Edit(c.ID, Device{}, nil, nil, nil, nil, &[]string{}); err != nil || m.Related != nil {
		t.Errorf("cleared: %v %v", err, m.Related)
	}
	many := make([]string, MaxRelated+1)
	for i := range many {
		m, _ := pub("", nil, Device{})
		many[i] = m.ID
	}
	if _, err := s.Edit(c.ID, Device{}, nil, nil, nil, nil, &many); err == nil {
		t.Error("over MaxRelated")
	}
}

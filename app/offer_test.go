package app

import (
	"context"
	"ldrop/dto"
	"testing"
	"time"

	"github.com/hashicorp/mdns"
)

func makeSession(id string) *dto.ShareSession {
	return &dto.ShareSession{
		SessionID: id,
		Name:      "s",
		Items:     []*dto.ShareItem{{ItemID: "i", Name: "n", Type: dto.ItemFile, Size: 1}},
	}
}

func TestOfferManager_AddShortID(t *testing.T) {
	m := NewOfferManager()
	o := m.Add(makeSession("0123456789abcdef"), nil, "peer", "", "", "")
	if o.ID != "0123456789ab" {
		t.Errorf("ID = %s, want 0123456789ab (first 12 hex)", o.ID)
	}
}

func TestOfferManager_AddCollision(t *testing.T) {
	m := NewOfferManager()
	m.Add(makeSession("aaaaaaaaaaaaXX"), nil, "", "", "", "")
	o2 := m.Add(makeSession("aaaaaaaaaaaaYY"), nil, "", "", "", "")
	if o2.ID != "aaaaaaaaaaaa-1" {
		t.Errorf("expected suffix on collision, got %s", o2.ID)
	}
}

func TestOfferManager_FindByPrefix(t *testing.T) {
	m := NewOfferManager()
	o := m.Add(makeSession("abcdef1234567890"), nil, "", "", "", "")

	got, ok := m.Find("abcd")
	if !ok || got.ID != o.ID {
		t.Fatalf("Find by prefix failed: %v ok=%v", got, ok)
	}

	m.Add(makeSession("abceXXXXXXXXXXXX"), nil, "", "", "", "")
	if _, ok := m.Find("abc"); ok {
		t.Error("ambiguous prefix should return false")
	}

	if _, ok := m.Find("zzz"); ok {
		t.Error("nonexistent should return false")
	}
}

func TestOfferManager_Remove(t *testing.T) {
	m := NewOfferManager()
	o := m.Add(makeSession("1111111122222222"), nil, "", "", "", "")
	m.Remove(o.ID)
	if _, ok := m.Find(o.ID); ok {
		t.Error("offer still present after Remove")
	}
	if len(m.List()) != 0 {
		t.Errorf("List has %d, want 0", len(m.List()))
	}
}

func TestOffer_DecideAndWait(t *testing.T) {
	m := NewOfferManager()
	o := m.Add(makeSession("ffffffff00000000"), nil, "", "", "", "")

	go o.Decide(true)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	ok, err := o.Wait(ctx)
	if err != nil || !ok {
		t.Fatalf("Wait returned ok=%v err=%v", ok, err)
	}

	if o.Decide(false) {
		t.Error("second Decide should return false")
	}
}

func TestOffer_WaitCtxCancel(t *testing.T) {
	m := NewOfferManager()
	o := m.Add(makeSession("ddddddddccccccccc"), nil, "", "", "", "")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ok, err := o.Wait(ctx)
	if err == nil || ok {
		t.Errorf("expected ctx error, got ok=%v err=%v", ok, err)
	}
}

func TestOfferManager_ActiveLifecycle(t *testing.T) {
	m := NewOfferManager()
	cancelled := false
	m.StartActive("abc123", makeSession("abc123xxxxxxxxxx"), func() { cancelled = true })

	if list := m.ActiveList(); len(list) != 1 || list[0].ID != "abc123" {
		t.Fatalf("ActiveList = %+v", list)
	}

	if id, ok := m.CancelActive("abc123"); !ok || id != "abc123" {
		t.Errorf("CancelActive: id=%s ok=%v", id, ok)
	}
	if !cancelled {
		t.Error("cancel func not called")
	}

	m.EndActive("abc123")
	if len(m.ActiveList()) != 0 {
		t.Error("ActiveList not empty after EndActive")
	}
}

func TestOfferManager_CancelActive_Prefix(t *testing.T) {
	m := NewOfferManager()
	called := false
	m.StartActive("deadbeef", makeSession("dead"), func() { called = true })

	if _, ok := m.CancelActive("dead"); !ok {
		t.Error("prefix match failed")
	}
	if !called {
		t.Error("cancel not called")
	}
}

var _ = mdns.ServiceEntry{}

package api

import (
	"context"
	"strings"
	"testing"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

func wishTitles(t *testing.T, r result) []string {
	t.Helper()
	list, ok := r.body["wishlist"].([]any)
	if !ok {
		t.Fatalf("no wishlist in %s", r.raw)
	}
	titles := make([]string, len(list))
	for i, it := range list {
		titles[i], _ = it.(map[string]any)["title"].(string)
	}
	return titles
}

func TestWishInputValidates(t *testing.T) {
	for _, in := range []wishInput{
		{},
		{Title: "   "},
		{Title: strings.Repeat("a", 121)},
		{Title: "Mug", URL: "javascript:alert(1)"},
		{Title: "Mug", URL: "ftp://example.com/mug"},
		{Title: "Mug", URL: "https://"},
		{Title: "Mug", Price: strings.Repeat("9", 31)},
		{Title: "Mug", Note: strings.Repeat("n", 201)},
	} {
		if _, err := in.item("w_1"); err == nil {
			t.Errorf("%+v: no error", in)
		}
	}
	w, err := wishInput{Title: " Mug ", URL: " https://example.com/mug ", Price: "$12", Note: "blue"}.item("w_1")
	if err != nil {
		t.Fatal(err)
	}
	if w.Title != "Mug" || w.URL != "https://example.com/mug" || w.Price != "$12" || w.Note != "blue" || w.ID != "w_1" {
		t.Errorf("item = %+v", w)
	}
}

func TestWishlist(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	tokens := inviteAll(t, s, q, eventID)
	alice, bob := tokens[ids["Alice"]], tokens[ids["Bob"]]

	if got := wishTitles(t, expect(t, do(t, s, "GET", "/v1/me/wishlist", alice, nil), 200)); len(got) != 0 {
		t.Fatalf("new list = %v", got)
	}
	expect(t, do(t, s, "POST", "/v1/me/wishlist", alice, map[string]string{"url": "https://example.com"}), 400)

	add := func(title string) string {
		r := expect(t, do(t, s, "POST", "/v1/me/wishlist", alice, map[string]string{"title": title, "url": "https://shop.example.com/" + title, "price": "$10"}), 201)
		return field(t, r, "item", "itemId")
	}
	scarf, mug, book := add("Scarf"), add("Mug"), add("Book")
	if got := wishTitles(t, expect(t, do(t, s, "GET", "/v1/me/wishlist", alice, nil), 200)); strings.Join(got, ",") != "Scarf,Mug,Book" {
		t.Fatalf("list = %v", got)
	}

	r := expect(t, do(t, s, "PUT", "/v1/me/wishlist/"+mug, alice, map[string]string{"title": "Big mug", "note": "green"}), 200)
	item := r.body["item"].(map[string]any)
	if item["title"] != "Big mug" || item["note"] != "green" || item["url"] != nil || item["price"] != nil {
		t.Errorf("edited item = %s", r.raw)
	}

	expect(t, do(t, s, "PUT", "/v1/me/wishlist/order", alice, map[string]any{"itemIds": []string{book, scarf}}), 409)
	expect(t, do(t, s, "PUT", "/v1/me/wishlist/order", alice, map[string]any{"itemIds": []string{book, book, scarf}}), 409)
	r = expect(t, do(t, s, "PUT", "/v1/me/wishlist/order", alice, map[string]any{"itemIds": []string{book, mug, scarf}}), 200)
	if got := wishTitles(t, r); strings.Join(got, ",") != "Book,Big mug,Scarf" {
		t.Errorf("reorder response = %v", got)
	}
	if got := wishTitles(t, expect(t, do(t, s, "GET", "/v1/me/wishlist", alice, nil), 200)); strings.Join(got, ",") != "Book,Big mug,Scarf" {
		t.Errorf("after reorder = %v", got)
	}
	add("Socks")
	if got := wishTitles(t, expect(t, do(t, s, "GET", "/v1/me/wishlist", alice, nil), 200)); got[len(got)-1] != "Socks" {
		t.Errorf("new idea not last: %v", got)
	}

	expect(t, do(t, s, "PUT", "/v1/me/wishlist/"+book, bob, map[string]string{"title": "Mine now"}), 404)
	expect(t, do(t, s, "DELETE", "/v1/me/wishlist/"+book, bob, nil), 404)
	if got := wishTitles(t, expect(t, do(t, s, "GET", "/v1/me/wishlist", bob, nil), 200)); len(got) != 0 {
		t.Errorf("Bob sees %v", got)
	}

	expect(t, do(t, s, "DELETE", "/v1/me/wishlist/"+scarf, alice, nil), 204)
	expect(t, do(t, s, "DELETE", "/v1/me/wishlist/"+scarf, alice, nil), 404)
	expect(t, do(t, s, "PUT", "/v1/me/wishlist/"+scarf, alice, map[string]string{"title": "Back"}), 404)

	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 200)
	pairs := requireOneCircle(t, st, eventID, 3)
	santa := tokens[pairs[ids["Alice"]].SantaID]
	r = expect(t, do(t, s, "GET", "/v1/me/santee", santa, nil), 200)
	if got := wishTitles(t, r); strings.Join(got, ",") != "Book,Big mug,Socks" {
		t.Errorf("santa sees %v", got)
	}
	if strings.Contains(r.raw, "rank") {
		t.Errorf("santee response leaks rank: %s", r.raw)
	}
}

func TestWishlistIsCapped(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob")
	alice := inviteAll(t, s, q, eventID)[ids["Alice"]]
	for range models.MaxWishes {
		expect(t, do(t, s, "POST", "/v1/me/wishlist", alice, map[string]string{"title": "Idea"}), 201)
	}
	r := expect(t, do(t, s, "POST", "/v1/me/wishlist", alice, map[string]string{"title": "One more"}), 409)
	if errCode(r) != "WISHLIST_FULL" {
		t.Errorf("code = %s", errCode(r))
	}
}

func TestRemovingAGuestDeletesTheirWishlist(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob")
	alice := inviteAll(t, s, q, eventID)[ids["Alice"]]
	expect(t, do(t, s, "POST", "/v1/me/wishlist", alice, map[string]string{"title": "Mug"}), 201)
	expect(t, do(t, s, "DELETE", "/v1/events/"+eventID+"/participants/"+ids["Alice"], hostToken, nil), 200)
	ws, err := st.ListWishes(context.Background(), eventID, ids["Alice"])
	if err != nil {
		t.Fatal(err)
	}
	if len(ws) != 0 {
		t.Errorf("%d wishes left after removal", len(ws))
	}
}

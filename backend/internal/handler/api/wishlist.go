package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

var errWishlistFull = apiErr(http.StatusConflict, "WISHLIST_FULL", models.ErrWishlistFull.Error())

type wishInput struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Price string `json:"price"`
	Note  string `json:"note"`
}

func (in wishInput) item(id string) (models.WishItem, error) {
	w := models.WishItem{ID: id}
	var err error
	if w.Title, err = text("title", in.Title, 120, true); err != nil {
		return w, err
	}
	if w.Price, err = text("price", in.Price, 30, false); err != nil {
		return w, err
	}
	if w.Note, err = text("note", in.Note, 200, false); err != nil {
		return w, err
	}
	if w.URL, err = text("url", in.URL, 2000, false); err != nil {
		return w, err
	}
	if w.URL != "" {
		u, err := url.Parse(w.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return w, badRequest("url must be an http or https link")
		}
	}
	return w, nil
}

func getWishlist(s *Server, ctx context.Context, c *call) (Response, error) {
	ws, err := s.Store.ListWishes(ctx, c.event.ID, c.me.ID)
	if err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusOK, map[string]any{"wishlist": ws}), nil
}

func addWish(s *Server, ctx context.Context, c *call) (Response, error) {
	var in wishInput
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	w, err := in.item(auth.NewID("w_"))
	if err != nil {
		return Response{}, err
	}
	w, err = s.Store.AddWish(ctx, c.event.ID, c.me.ID, w)
	if errors.Is(err, models.ErrWishlistFull) {
		return Response{}, errWishlistFull
	}
	if err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusCreated, map[string]any{"item": w}), nil
}

func updateWish(s *Server, ctx context.Context, c *call) (Response, error) {
	var in wishInput
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	w, err := in.item(c.params["itemId"])
	if err != nil {
		return Response{}, err
	}
	if w, err = s.Store.UpdateWish(ctx, c.event.ID, c.me.ID, w); err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusOK, map[string]any{"item": w}), nil
}

func deleteWish(s *Server, ctx context.Context, c *call) (Response, error) {
	if err := s.Store.DeleteWish(ctx, c.event.ID, c.me.ID, c.params["itemId"]); err != nil {
		return Response{}, err
	}
	return noContent(), nil
}

func reorderWishlist(s *Server, ctx context.Context, c *call) (Response, error) {
	var in struct {
		ItemIDs []string `json:"itemIds"`
	}
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	ws, err := s.Store.ListWishes(ctx, c.event.ID, c.me.ID)
	if err != nil {
		return Response{}, err
	}
	if !sameItems(ws, in.ItemIDs) {
		return Response{}, apiErr(http.StatusConflict, "CONFLICT", "the list changed; reload it and try again")
	}
	if err := s.Store.ReorderWishes(ctx, c.event.ID, c.me.ID, in.ItemIDs); err != nil {
		return Response{}, err
	}
	byID := make(map[string]models.WishItem, len(ws))
	for _, w := range ws {
		byID[w.ID] = w
	}
	out := make([]models.WishItem, len(in.ItemIDs))
	for i, id := range in.ItemIDs {
		out[i] = byID[id]
		out[i].Rank = i
	}
	return jsonResponse(http.StatusOK, map[string]any{"wishlist": out}), nil
}

func sameItems(ws []models.WishItem, ids []string) bool {
	if len(ws) != len(ids) {
		return false
	}
	have := make(map[string]bool, len(ws))
	for _, w := range ws {
		have[w.ID] = true
	}
	for _, id := range ids {
		if !have[id] {
			return false
		}
		delete(have, id)
	}
	return true
}

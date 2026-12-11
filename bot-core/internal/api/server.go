package api

import (
	"Trainsales/internal/worker"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var mskZone = time.FixedZone("MSK", 3*60*60)

type Handler struct {
	worker *worker.Worker
}

func NewServer(addr string, w *worker.Worker) *http.Server {
	h := &Handler{worker: w}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", h.health)
	mux.HandleFunc("POST /tracks", h.createTrack)
	mux.HandleFunc("GET /tracks", h.getTracks)
	mux.HandleFunc("DELETE /tracks/{id}", h.deleteTrack)

	return &http.Server{
		Addr:    addr,
		Handler: mux,
	}
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) createTrack(w http.ResponseWriter, r *http.Request) {
	var req worker.Request
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "некорректный JSON")
		return
	}

	req.From = strings.TrimSpace(req.From)
	req.To = strings.TrimSpace(req.To)
	req.Date = strings.TrimSpace(req.Date)
	req.Class = strings.ToLower(strings.TrimSpace(req.Class))

	if req.ChatID == 0 || req.From == "" || req.To == "" || req.Date == "" || req.NumberOfPeople <= 0 {
		writeError(w, http.StatusBadRequest, "обязательные поля: chat_id, from, to, date, number_of_people (> 0)")
		return
	}

	if req.MaxPrice < 0 {
		writeError(w, http.StatusBadRequest, "max_price не может быть отрицательной")
		return
	}

	if _, err := time.Parse("2006-01-02", req.Date); err != nil {
		writeError(w, http.StatusBadRequest, "date должна быть в формате YYYY-MM-DD")
		return
	}

	todayMSK := time.Now().In(mskZone).Format("2006-01-02")
	if req.Date < todayMSK {
		writeError(w, http.StatusBadRequest, "нельзя отслеживать дату в прошлом")
		return
	}

	id, err := h.worker.AddRequest(req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "не удалось сохранить заявку")
		return
	}

	req.ID = id
	writeJSON(w, http.StatusCreated, req)
}

func (h *Handler) getTracks(w http.ResponseWriter, r *http.Request) {
	chatIDStr := r.URL.Query().Get("chat_id")
	if chatIDStr == "" {
		writeError(w, http.StatusBadRequest, "нужен параметр chat_id")
		return
	}

	chatID, err := strconv.ParseInt(chatIDStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "chat_id должен быть числом")
		return
	}

	tracks, err := h.worker.GetUserRequests(chatID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "не удалось прочитать заявки")
		return
	}

	// Чтобы в JSON всегда возвращался [], а не null, если заявок нет
	if tracks == nil {
		tracks = []worker.Request{}
	}

	writeJSON(w, http.StatusOK, tracks)
}

func (h *Handler) deleteTrack(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "некорректный id заявки")
		return
	}

	deleted, err := h.worker.RemoveRequest(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "не удалось удалить заявку")
		return
	}
	if !deleted {
		writeError(w, http.StatusNotFound, "заявка не найдена")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

package hub

import (
	"encoding/json"
	"log"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"once-mail/internal/config"
)

const (
	writeWait  = 10 * time.Second
	pongWait   = 60 * time.Second
	pingPeriod = (pongWait * 9) / 10
)

// Hub manages all WebSocket connections and routes emails to the correct client.
type Hub struct {
	mu      sync.RWMutex
	clients map[string]*client
	config  *config.Config
}

type client struct {
	shortID string
	conn    *websocket.Conn
	hub     *Hub
	sendCh  chan []byte
	done    chan struct{}
}

// WSMessage is the JSON message format between client and server.
type WSMessage struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
	ID   string          `json:"id,omitempty"`
}

// MailData represents an email to be sent to the client.
type MailData struct {
	Headers map[string]string `json:"headers"`
	HTML    string            `json:"html"`
	Text    string            `json:"text"`
}

func New(cfg *config.Config) *Hub {
	return &Hub{
		clients: make(map[string]*client),
		config:  cfg,
	}
}

func (h *Hub) register(shortID string, c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c.shortID = shortID
	h.clients[shortID] = c
}

func (h *Hub) unregister(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if existing, ok := h.clients[c.shortID]; ok && existing == c {
		delete(h.clients, c.shortID)
	}
}

// DeliverMail sends pre-serialized mail JSON to the client with the matching shortID.
func (h *Hub) DeliverMail(shortID string, mailJSON []byte) {
	h.mu.RLock()
	c, ok := h.clients[shortID]
	h.mu.RUnlock()

	if !ok {
		return
	}

	msg := make([]byte, 0, 22+len(mailJSON))
	msg = append(msg, `{"type":"mail","data":`...)
	msg = append(msg, mailJSON...)
	msg = append(msg, '}')

	select {
	case c.sendCh <- msg:
	default:
		log.Printf("Client %s send buffer full, dropping mail", shortID)
	}
}

func (c *client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()

	for {
		select {
		case msg, ok := <-c.sendCh:
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				c.conn.WriteMessage(websocket.CloseMessage, nil)
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
			for n := len(c.sendCh); n > 0; n-- {
				extra := <-c.sendCh
				if err := c.conn.WriteMessage(websocket.TextMessage, extra); err != nil {
					return
				}
			}
		case <-ticker.C:
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-c.done:
			return
		}
	}
}

func (c *client) sendJSON(msg WSMessage) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	select {
	case c.sendCh <- data:
	default:
	}
}

// HandleConnection processes incoming WebSocket messages from a client.
func (h *Hub) HandleConnection(conn *websocket.Conn) {
	c := &client{
		conn:   conn,
		hub:    h,
		sendCh: make(chan []byte, 32),
		done:   make(chan struct{}),
	}

	conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	go c.writePump()

	defer func() {
		h.unregister(c)
		close(c.done)
		conn.Close()
	}()

	for {
		var msg WSMessage
		if err := conn.ReadJSON(&msg); err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure) {
				log.Printf("WebSocket read error: %v", err)
			}
			break
		}

		switch msg.Type {
		case "request_shortid":
			h.unregister(c)
			newID := generateShortID()
			h.register(newID, c)
			c.sendJSON(WSMessage{Type: "shortid", ID: newID})

		case "set_shortid":
			id := strings.TrimSpace(msg.ID)
			if id == "" || h.config.CheckBlackList(id) {
				break
			}
			h.unregister(c)
			h.register(id, c)
			c.sendJSON(WSMessage{Type: "shortid", ID: id})
		}
	}
}

const shortIDChars = "abcdefghijklmnopqrstuvwxyz0123456789"
const shortIDLength = 8

func generateShortID() string {
	b := make([]byte, shortIDLength)
	for i := range b {
		b[i] = shortIDChars[rand.IntN(len(shortIDChars))]
	}
	return string(b)
}

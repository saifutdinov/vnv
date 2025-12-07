package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v4"
)

//
// ────────────────────────────────────────────────────────────────────────────────
//   CARD STRUCTURES
// ────────────────────────────────────────────────────────────────────────────────
//

type Rank string

var Ranks = []Rank{"A", "2", "3", "4", "5", "6", "7", "8", "9", "10", "J", "Q", "K"}

type Card struct {
	Rank Rank `json:"rank"`
}

//
// ────────────────────────────────────────────────────────────────────────────────
//   PLAYER
// ────────────────────────────────────────────────────────────────────────────────
//

type PlayerID string

type Player struct {
	ID       PlayerID `json:"id"`
	Name     string   `json:"name"`
	Hand     []Card   `json:"hand"`
	IsLeader bool     `json:"is_leader"`
}

//
// ────────────────────────────────────────────────────────────────────────────────
//   GAME STATE
// ────────────────────────────────────────────────────────────────────────────────
//

type GamePhase string

const (
	PhaseLobby   GamePhase = "lobby"
	PhasePlaying GamePhase = "playing"
	PhaseFinish  GamePhase = "finish"
)

type TurnClaim struct {
	ClaimedRank Rank     `json:"claimed_rank"`
	Count       int      `json:"count"`
	ByPlayer    PlayerID `json:"by_player"`
	StartIndex  int      `json:"start_index"`
}

type GameState struct {
	RoomID        string    `json:"room_id"`
	Phase         GamePhase `json:"phase"`
	Players       []Player  `json:"players"`
	CurrentPlayer PlayerID  `json:"current_player"`

	CenterStack   []Card     `json:"center_stack"`
	LastClaim     *TurnClaim `json:"last_claim,omitempty"`
	DrawPile      []Card     `json:"draw_pile"`
	DiscardPile   []Card     `json:"discard_pile"`
	Logs          []string   `json:"logs"`
	IsRoundActive bool       `json:"is_round_active"`
	FixedRank     *Rank      `json:"fixed_rank,omitempty"`
	Winner        *PlayerID  `json:"winner,omitempty"`
}

//
// ────────────────────────────────────────────────────────────────────────────────
//   ROOM
// ────────────────────────────────────────────────────────────────────────────────
//

type Room struct {
	ID      string
	State   *GameState
	Clients map[*websocket.Conn]PlayerID
	Mu      sync.Mutex
}

func NewRoom(id string) *Room {
	return &Room{
		ID: id,
		State: &GameState{
			RoomID:        id,
			Phase:         PhaseLobby,
			Players:       []Player{},
			CenterStack:   []Card{},
			DrawPile:      []Card{},
			DiscardPile:   []Card{},
			Logs:          []string{},
			IsRoundActive: false,
		},
		Clients: map[*websocket.Conn]PlayerID{},
	}
}

func (r *Room) addLog(text string) {
	r.State.Logs = append(r.State.Logs, text)
}

func (r *Room) playerName(id PlayerID) string {
	for _, p := range r.State.Players {
		if p.ID == id {
			return p.Name
		}
	}
	return "?"
}

func (r *Room) getPlayer(id PlayerID) *Player {
	for i := range r.State.Players {
		if r.State.Players[i].ID == id {
			return &r.State.Players[i]
		}
	}
	return nil
}

func (r *Room) addPlayer(name string) PlayerID {
	r.Mu.Lock()
	defer r.Mu.Unlock()

	id := PlayerID(randomID())
	player := Player{
		ID:       id,
		Name:     name,
		IsLeader: len(r.State.Players) == 0,
		Hand:     []Card{},
	}

	r.State.Players = append(r.State.Players, player)
	r.addLog(fmt.Sprintf("%s вошёл в комнату", name))

	return id
}

//
// ────────────────────────────────────────────────────────────────────────────────
//   INITIAL DEAL + REFILL
// ────────────────────────────────────────────────────────────────────────────────
//

func (r *Room) dealCards() {
	deck := generateDeck()
	shuffle(deck)

	n := len(r.State.Players)
	if n == 0 {
		return
	}

	var handSize int
	switch n {
	case 2:
		handSize = 8
	case 3:
		handSize = 6
	default:
		handSize = 4
	}

	idx := 0
	for i := 0; i < n; i++ {
		for j := 0; j < handSize; j++ {
			if idx >= len(deck) {
				break
			}
			r.State.Players[i].Hand = append(r.State.Players[i].Hand, deck[idx])
			idx++
		}
	}

	if idx < len(deck) {
		r.State.DrawPile = deck[idx:]
	} else {
		r.State.DrawPile = []Card{}
	}
}

// Автодобор после окончания раунда (никогда в середине)
func (r *Room) refillHands() {
	if r.State.IsRoundActive {
		return
	}

	n := len(r.State.Players)
	if n == 0 {
		return
	}

	var target int
	switch n {
	case 2:
		target = 8
	case 3:
		target = 6
	default:
		target = 4
	}

	for i := range r.State.Players {
		hand := &r.State.Players[i].Hand

		if len(*hand) >= target {
			continue
		}
		if len(r.State.DrawPile) == 0 {
			continue
		}

		need := target - len(*hand)
		if need > len(r.State.DrawPile) {
			need = len(r.State.DrawPile)
		}

		*hand = append(*hand, r.State.DrawPile[:need]...)
		r.State.DrawPile = r.State.DrawPile[need:]
	}
}

//
// ────────────────────────────────────────────────────────────────────────────────
//   TURN LOGIC
// ────────────────────────────────────────────────────────────────────────────────
//

func (r *Room) nextPlayer() {
	if len(r.State.Players) == 0 {
		return
	}

	ids := make([]PlayerID, len(r.State.Players))
	for i, p := range r.State.Players {
		ids[i] = p.ID
	}

	if r.State.CurrentPlayer == "" {
		r.State.CurrentPlayer = ids[0]
		return
	}

	for i, id := range ids {
		if id == r.State.CurrentPlayer {
			r.State.CurrentPlayer = ids[(i+1)%len(ids)]
			return
		}
	}
}

func (r *Room) isPlayersTurn(id PlayerID) bool {
	return r.State.CurrentPlayer == id
}

//
// ────────────────────────────────────────────────────────────────────────────────
//   CHECK WINNER
// ────────────────────────────────────────────────────────────────────────────────
//

// Побеждает игрок, если:
// • у него 0 карт
// • колода добора пуста
// • раунд завершён
func (r *Room) checkWinAfterRefill() bool {
	if len(r.State.DrawPile) != 0 {
		return false
	}

	for i := range r.State.Players {
		if len(r.State.Players[i].Hand) == 0 {
			w := r.State.Players[i].ID
			r.State.Winner = &w
			r.State.Phase = PhaseFinish
			r.addLog(fmt.Sprintf("🎉 Победитель: %s", r.State.Players[i].Name))
			return true
		}
	}
	return false
}

//
// ────────────────────────────────────────────────────────────────────────────────
//   ACTION: PLAY CARDS
// ────────────────────────────────────────────────────────────────────────────────
//

func (r *Room) handlePlay(pid PlayerID, cardIndices []int, claimed Rank) {
	r.Mu.Lock()
	defer r.Mu.Unlock()

	if r.State.Phase != PhasePlaying || !r.isPlayersTurn(pid) {
		return
	}

	pl := r.getPlayer(pid)
	if pl == nil || len(pl.Hand) == 0 {
		return
	}

	// Если раунд начинается — фиксируем ранг
	if !r.State.IsRoundActive {
		r.State.IsRoundActive = true
		r.State.FixedRank = &claimed
	} else {
		// иначе — ранг должен совпадать с фиксированным
		if r.State.FixedRank != nil && claimed != *r.State.FixedRank {
			return
		}
	}

	start := len(r.State.CenterStack)
	var chosen []Card
	newHand := make([]Card, 0, len(pl.Hand))

	for i := 0; i < len(pl.Hand); i++ {
		isPicked := false
		for _, idx := range cardIndices {
			if idx == i {
				chosen = append(chosen, pl.Hand[i])
				isPicked = true
				break
			}
		}
		if !isPicked {
			newHand = append(newHand, pl.Hand[i])
		}
	}

	if len(chosen) == 0 {
		return
	}

	pl.Hand = newHand
	r.State.CenterStack = append(r.State.CenterStack, chosen...)

	r.State.LastClaim = &TurnClaim{
		ClaimedRank: claimed,
		Count:       len(chosen),
		ByPlayer:    pid,
		StartIndex:  start,
	}

	r.addLog(fmt.Sprintf("%s кладёт %d карт, заявляя %s",
		pl.Name, len(chosen), claimed))

	r.nextPlayer()
}

//
// ────────────────────────────────────────────────────────────────────────────────
//   ACTION: DOUBT (НЕ ВЕРЮ)
// ────────────────────────────────────────────────────────────────────────────────
//

func (r *Room) handleDoubt(pid PlayerID) {
	r.Mu.Lock()
	defer r.Mu.Unlock()

	if r.State.Phase != PhasePlaying ||
		r.State.LastClaim == nil ||
		!r.State.IsRoundActive {
		return
	}

	claim := r.State.LastClaim
	if claim.StartIndex < 0 || claim.StartIndex > len(r.State.CenterStack) {
		return
	}
	batch := r.State.CenterStack[claim.StartIndex:]

	isTrue := true
	for _, c := range batch {
		if c.Rank != claim.ClaimedRank {
			isTrue = false
			break
		}
	}

	var loser PlayerID

	if isTrue {
		// сомневающийся ошибся — он забирает ВСЁ
		loser = pid
		r.addLog(fmt.Sprintf("%s говорит 'Не верю', но это правда → забирает ВСЮ стопку",
			r.playerName(pid)))
	} else {
		// сомневающийся прав — лжец забирает всю стопку
		loser = claim.ByPlayer
		r.addLog(fmt.Sprintf("%s говорит 'Не верю' и был прав → %s забирает стопку",
			r.playerName(pid), r.playerName(claim.ByPlayer)))
	}

	for i := range r.State.Players {
		if r.State.Players[i].ID == loser {
			r.State.Players[i].Hand =
				append(r.State.Players[i].Hand, r.State.CenterStack...)
		}
	}

	r.State.CenterStack = []Card{}
	r.State.LastClaim = nil
	r.State.IsRoundActive = false
	r.State.FixedRank = nil

	// автодобор
	r.refillHands()

	// проверка победы
	if r.checkWinAfterRefill() {
		return
	}

	r.nextPlayer()
}

//
// ────────────────────────────────────────────────────────────────────────────────
//   ACTION: TRUST (ВЕРЮ)
// ────────────────────────────────────────────────────────────────────────────────
//

func (r *Room) handleTrust(pid PlayerID) {
	r.Mu.Lock()
	defer r.Mu.Unlock()

	if r.State.Phase != PhasePlaying ||
		r.State.LastClaim == nil ||
		!r.State.IsRoundActive {
		return
	}

	claim := r.State.LastClaim
	if claim.StartIndex < 0 || claim.StartIndex > len(r.State.CenterStack) {
		return
	}
	batch := r.State.CenterStack[claim.StartIndex:]

	isTrue := true
	for _, c := range batch {
		if c.Rank != claim.ClaimedRank {
			isTrue = false
			break
		}
	}

	if isTrue {
		// вера — и правда → вся стопка в сброс
		r.addLog(fmt.Sprintf("%s говорит 'Верю', и это правда → стопка в сброс",
			r.playerName(pid)))
		r.State.DiscardPile = append(r.State.DiscardPile, r.State.CenterStack...)
		r.State.CenterStack = []Card{}
	} else {
		// вера ошибочна → игрок забирает ТОЛЬКО последнюю партию
		r.addLog(fmt.Sprintf("%s говорит 'Верю', но это ложь → забирает последнюю партию",
			r.playerName(pid)))

		for i := range r.State.Players {
			if r.State.Players[i].ID == pid {
				r.State.Players[i].Hand =
					append(r.State.Players[i].Hand, batch...)
			}
		}

		r.State.CenterStack = r.State.CenterStack[:claim.StartIndex]
	}

	r.State.LastClaim = nil
	r.State.IsRoundActive = false
	r.State.FixedRank = nil

	// автодобор
	r.refillHands()

	// проверка победы
	if r.checkWinAfterRefill() {
		return
	}

	r.nextPlayer()
}

//
// ────────────────────────────────────────────────────────────────────────────────
//   DECK GENERATION
// ────────────────────────────────────────────────────────────────────────────────
//

func generateDeck() []Card {
	deck := make([]Card, 0, 52)
	for i := 0; i < 4; i++ {
		for _, r := range Ranks {
			deck = append(deck, Card{Rank: r})
		}
	}
	return deck
}

func shuffle(deck []Card) {
	rand.Shuffle(len(deck), func(i, j int) {
		deck[i], deck[j] = deck[j], deck[i]
	})
}

func randomID() string {
	s := []rune("abcdefghijklmnopqrstuvwxyz0123456789")
	b := make([]rune, 6)
	for i := range b {
		b[i] = s[rand.Intn(len(s))]
	}
	return string(b)
}

//
// ────────────────────────────────────────────────────────────────────────────────
//   WEBSOCKET LAYER
// ────────────────────────────────────────────────────────────────────────────────
//

type WSMessage struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

type MsgJoin struct {
	Name string `json:"name"`
}

type MsgPlay struct {
	CardIdx     []int `json:"cards_indices"`
	ClaimedRank Rank  `json:"claimed_rank"`
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

var (
	rooms   = map[string]*Room{}
	roomsMu sync.Mutex
)

func wsHandler(c echo.Context) error {
	roomID := c.Param("id")

	roomsMu.Lock()
	room, ok := rooms[roomID]
	roomsMu.Unlock()
	if !ok {
		return c.JSON(http.StatusNotFound, "room not found")
	}

	conn, err := upgrader.Upgrade(c.Response(), c.Request(), nil)
	if err != nil {
		return err
	}
	defer conn.Close()

	var pid PlayerID

	for {
		_, msgBytes, err := conn.ReadMessage()
		if err != nil {
			room.Mu.Lock()
			delete(room.Clients, conn)
			room.Mu.Unlock()
			return nil
		}

		var msg WSMessage
		if err := json.Unmarshal(msgBytes, &msg); err != nil {
			continue
		}

		switch msg.Type {

		case "join":
			var j MsgJoin
			_ = json.Unmarshal(msg.Payload, &j)
			pid = room.addPlayer(j.Name)

			room.Mu.Lock()
			room.Clients[conn] = pid
			room.Mu.Unlock()

		case "start":
			room.Mu.Lock()
			if room.State.Phase == PhaseLobby {
				if len(room.State.Players) == 0 {
					room.Mu.Unlock()
					break
				}
				room.State.Phase = PhasePlaying
				room.dealCards()
				room.State.CurrentPlayer = room.State.Players[0].ID
				room.addLog("Игра началась")
			}
			room.Mu.Unlock()

		case "play":
			var p MsgPlay
			_ = json.Unmarshal(msg.Payload, &p)
			room.handlePlay(pid, p.CardIdx, p.ClaimedRank)

		case "trust":
			room.handleTrust(pid)

		case "doubt":
			room.handleDoubt(pid)
		}

		room.broadcastState()
	}
}

func (r *Room) broadcastState() {
	msg := WSMessage{
		Type:    "state",
		Payload: mustJSON(r.State),
	}
	for ws := range r.Clients {
		_ = ws.WriteJSON(msg)
	}
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

//
// ────────────────────────────────────────────────────────────────────────────────
//   HTTP SERVER
// ────────────────────────────────────────────────────────────────────────────────
//

func createRoom(c echo.Context) error {
	id := randomID()

	roomsMu.Lock()
	rooms[id] = NewRoom(id)
	roomsMu.Unlock()

	return c.JSON(http.StatusOK, map[string]string{
		"room_id": id,
	})
}

func main() {
	rand.Seed(time.Now().UnixNano())
	e := echo.New()

	e.Static("/", "static")
	e.POST("/api/room", createRoom)
	e.GET("/ws/room/:id", wsHandler)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Println("Server running on http://localhost:" + port)
	log.Fatal(e.Start(":" + port))
}

// ──────────────────────────────────────────────────────────────────────────────
//   GLOBAL CONSTANTS & ELEMENTS
// ──────────────────────────────────────────────────────────────────────────────

const RANKS = ["A","2","3","4","5","6","7","8","9","10","J","Q","K"];

let ws = null;
let state = null;
let myName = null;
let selectedRank = null;
let draggedCard = null;
let prevDiscardCount = 0;

// DOM
const joinScreen = document.getElementById("joinScreen");
const playScreen = document.getElementById("playScreen");

const nameInput = document.getElementById("nameInput");
const roomInput = document.getElementById("roomInput");

const createBtn = document.getElementById("createBtn");
const joinBtn = document.getElementById("joinBtn");
const copyLinkBtn = document.getElementById("copyLinkBtn");

const startBtn = document.getElementById("startBtn");
const exitBtn = document.getElementById("exitBtn");

const playersAroundEl = document.getElementById("playersAround");

const deckCountEl = document.getElementById("deckCount");
const centerCountEl = document.getElementById("centerCount");
const discardCountEl = document.getElementById("discardCount");

const roundInfoEl = document.getElementById("roundInfo");
const fixedRankValueEl = document.getElementById("fixedRankValue");

const logListEl = document.getElementById("logList");
const rankPickerEl = document.getElementById("rankPicker");
const selectedZone = document.getElementById("selectedZone");
const handContainer = document.getElementById("hand");

const playBtn = document.getElementById("playBtn");
const trustBtn = document.getElementById("trustBtn");
const doubtBtn = document.getElementById("doubtBtn");

// ──────────────────────────────────────────────────────────────────────────────
//   LOCAL STORAGE HELPERS
// ──────────────────────────────────────────────────────────────────────────────

function lsGet(key, def = "") {
    try {
        const v = localStorage.getItem(key);
        return v === null ? def : v;
    } catch {
        return def;
    }
}

function lsSet(key, val) {
    try { localStorage.setItem(key, val); } catch {}
}

function saveHandOrder(indices) {
    if (!myName) return;
    lsSet("hand_order_" + myName, JSON.stringify(indices));
}

function loadHandOrder() {
    if (!myName) return [];
    try {
        const s = localStorage.getItem("hand_order_" + myName);
        if (!s) return [];
        const arr = JSON.parse(s);
        return Array.isArray(arr) ? arr : [];
    } catch {
        return [];
    }
}

// ──────────────────────────────────────────────────────────────────────────────
//   SCREEN SWITCHING
// ──────────────────────────────────────────────────────────────────────────────

function showJoinScreen() {
    joinScreen.classList.remove("hidden");
    playScreen.classList.add("hidden");
}

function showPlayScreen() {
    joinScreen.classList.add("hidden");
    playScreen.classList.remove("hidden");
}

// ──────────────────────────────────────────────────────────────────────────────
//   WEBSOCKET CONNECTION
// ──────────────────────────────────────────────────────────────────────────────

function connect(roomId) {
    const proto = location.protocol === "https:" ? "wss://" : "ws://";
    ws = new WebSocket(proto + location.host + "/ws/room/" + roomId);

    ws.onopen = () => {
        ws.send(JSON.stringify({
            type: "join",
            payload: { name: myName }
        }));
    };

    ws.onmessage = evt => {
        let msg;
        try { msg = JSON.parse(evt.data); } catch { return; }

        if (msg.type === "state") {
            state = msg.payload;
            renderState();
        }
    };

    ws.onclose = () => {
        showJoinScreen();
        state = null;
    };
}

// ──────────────────────────────────────────────────────────────────────────────
//   MAIN STATE RENDERER
// ──────────────────────────────────────────────────────────────────────────────

function renderState() {
    if (!state) return;
    showPlayScreen();

    renderPlayers();
    renderPiles();
    renderRoundInfo();
    renderLog();

    ensureRankPicker();
    updateRankPicker();

    renderHand();
}

/* Render players */
function renderPlayers() {
    playersAroundEl.innerHTML = "";
    if (!state.players) return;

    const me = state.players.find(p => p.name === myName);

    state.players.forEach(p => {
        const wrap = document.createElement("div");
        wrap.className = "player-seat";
        if (state.current_player === p.id) {
            wrap.classList.add("player-turn");
        }

        const n = document.createElement("div");
        n.textContent = p.name + (p.name === myName ? " (Вы)" : "");

        const c = document.createElement("div");
        c.textContent = `${p.hand?.length || 0} карт`;

        wrap.appendChild(n);
        wrap.appendChild(c);
        playersAroundEl.appendChild(wrap);
    });

    if (me?.is_leader && state.phase === "lobby") {
        startBtn.classList.remove("hidden");
    } else {
        startBtn.classList.add("hidden");
    }
}

/* Piles: deck, center, discard */
function renderPiles() {
    const deck = state.draw_pile?.length || 0;
    const center = state.center_stack?.length || 0;
    const discard = state.discard_pile?.length || 0;

    deckCountEl.textContent = deck;
    centerCountEl.textContent = center;
    discardCountEl.textContent = discard;

    if (discard > prevDiscardCount) {
        discardCountEl.classList.add("discard-animation");
        setTimeout(() => discardCountEl.classList.remove("discard-animation"), 350);
    }
    prevDiscardCount = discard;
}

/* Round info */
function renderRoundInfo() {
    if (state.is_round_active && state.fixed_rank) {
        roundInfoEl.classList.remove("hidden");
        fixedRankValueEl.textContent = state.fixed_rank;
    } else {
        roundInfoEl.classList.add("hidden");
    }
}

/* Log panel */
function renderLog() {
    logListEl.innerHTML = "";
    (state.logs || []).forEach(line => {
        const e = document.createElement("div");
        e.className = "log-entry";
        e.textContent = line;
        logListEl.appendChild(e);
    });
    logListEl.scrollTop = logListEl.scrollHeight;
}

// ──────────────────────────────────────────────────────────────────────────────
//   RANK PICKER
// ──────────────────────────────────────────────────────────────────────────────

function ensureRankPicker() {
    if (rankPickerEl.children.length > 0) return;

    RANKS.forEach(r => {
        const b = document.createElement("div");
        b.className = "rank-btn";
        b.dataset.rank = r;
        b.textContent = r;

        b.onclick = () => {
            if (state.is_round_active && state.fixed_rank && state.fixed_rank !== r) return;
            selectedRank = r;
            updateRankPicker();
        };

        rankPickerEl.appendChild(b);
    });
}

function updateRankPicker() {
    const fixed = state.fixed_rank;

    document.querySelectorAll(".rank-btn").forEach(btn => {
        const r = btn.dataset.rank;

        btn.classList.remove("rank-selected");
        btn.style.opacity = "1";
        btn.style.pointerEvents = "auto";

        if (fixed) {
            if (r !== fixed) {
                btn.style.opacity = "0.25";
                btn.style.pointerEvents = "none";
            } else {
                btn.classList.add("rank-selected");
                selectedRank = fixed;
            }
        } else {
            if (selectedRank === r) btn.classList.add("rank-selected");
        }
    });
}

// ──────────────────────────────────────────────────────────────────────────────
//   CREATE CARD ELEMENT
// ──────────────────────────────────────────────────────────────────────────────

function createCard(card, index) {
    const el = document.createElement("div");
    el.className = "card";
    el.textContent = card.rank;
    el.dataset.index = index;
    el.dataset.rank = card.rank; // apply color scheme

    el.draggable = true;

    el.addEventListener("dragstart", () => {
        draggedCard = el;
        el.classList.add("dragging");
    });

    el.addEventListener("dragend", () => {
        el.classList.remove("dragging");
        el.classList.add("drop-animate");
        setTimeout(() => el.classList.remove("drop-animate"), 250);
        draggedCard = null;

        saveHandOrder(getHandOrder());
    });

    return el;
}

function getHandOrder() {
    return [...handContainer.children].map(c => Number(c.dataset.index));
}

// ──────────────────────────────────────────────────────────────────────────────
//   HAND RENDERING
// ──────────────────────────────────────────────────────────────────────────────

function renderHand() {
    handContainer.innerHTML = "";
    selectedZone.innerHTML = "";

    if (!state?.players) return;
    const me = state.players.find(p => p.name === myName);
    if (!me || !me.hand) return;

    const len = me.hand.length;
    const savedOrder = loadHandOrder();

    let order = savedOrder.length === len ? savedOrder : [...Array(len).keys()];

    order.forEach(i => {
        const card = me.hand[i];
        const el = createCard(card, i);
        handContainer.appendChild(el);
    });

    playBtn.disabled = (len === 0);
}

// ──────────────────────────────────────────────────────────────────────────────
//   DRAG & DROP HAND SORTING
// ──────────────────────────────────────────────────────────────────────────────

handContainer.addEventListener("dragover", e => {
    e.preventDefault();
    if (!draggedCard) return;

    const after = getDragAfterElement(handContainer, e.clientX);
    if (!after) handContainer.appendChild(draggedCard);
    else handContainer.insertBefore(draggedCard, after);
});

// Move card to selected zone
selectedZone.addEventListener("dragover", e => {
    e.preventDefault();
    if (draggedCard && draggedCard.parentNode !== selectedZone) {
        selectedZone.appendChild(draggedCard);
    }
});

selectedZone.addEventListener("dragenter", () => {
    selectedZone.classList.add("drag-over");
});
selectedZone.addEventListener("dragleave", () => {
    selectedZone.classList.remove("drag-over");
});
selectedZone.addEventListener("drop", () => {
    selectedZone.classList.remove("drag-over");
});

function getDragAfterElement(container, x) {
    const others = [...container.querySelectorAll(".card:not(.dragging)")];
    let closest = { offset: -Infinity, element: null };

    others.forEach(child => {
        const box = child.getBoundingClientRect();
        const offset = x - (box.left + box.width / 2);
        if (offset < 0 && offset > closest.offset) {
            closest = { offset, element: child };
        }
    });

    return closest.element;
}

function getSelectedIndices() {
    return [...selectedZone.children].map(c => Number(c.dataset.index));
}

// ──────────────────────────────────────────────────────────────────────────────
//   BUTTON HANDLERS
// ──────────────────────────────────────────────────────────────────────────────

createBtn.onclick = async () => {
    const name = nameInput.value.trim();
    if (!name) return;

    myName = name;
    lsSet("veriu_name", name);

    const res = await fetch("/api/room", { method: "POST" });
    const data = await res.json();
    const id = data.room_id;

    roomInput.value = id;
    lsSet("veriu_room", id);

    // Update URL
    const newUrl = `${location.pathname}?room=${id}`;
    window.history.replaceState(null, "", newUrl);

    connect(id);
};

joinBtn.onclick = () => {
    const name = nameInput.value.trim();
    const id = roomInput.value.trim();
    if (!name || !id) return;

    myName = name;
    lsSet("veriu_name", name);
    lsSet("veriu_room", id);

    connect(id);
};

copyLinkBtn.onclick = () => {
    const id = roomInput.value.trim();
    if (!id) return;

    const link = `${location.origin}${location.pathname}?room=${id}`;
    navigator.clipboard.writeText(link).then(() => {
        copyLinkBtn.textContent = "Скопировано!";
        setTimeout(() => (copyLinkBtn.textContent = "Скопировать ссылку"), 1200);
    });
};

startBtn.onclick = () => {
    if (ws) ws.send(JSON.stringify({ type: "start", payload: {} }));
};

playBtn.onclick = () => {
    if (!ws || !state) return;

    const indices = getSelectedIndices();
    if (!indices.length || !selectedRank) return;

    [...selectedZone.children].forEach(card => {
        card.style.animation = "flyToCenter 0.35s ease forwards";
    });

    ws.send(JSON.stringify({
        type: "play",
        payload: { cards_indices: indices, claimed_rank: selectedRank }
    }));
};

trustBtn.onclick = () => {
    if (ws) ws.send(JSON.stringify({ type: "trust", payload: {} }));
};

doubtBtn.onclick = () => {
    if (ws) ws.send(JSON.stringify({ type: "doubt", payload: {} }));
};

exitBtn.onclick = () => {
    try { ws?.close(); } catch {}
    try {
        localStorage.removeItem("veriu_name");
        localStorage.removeItem("veriu_room");
        if (myName) localStorage.removeItem("hand_order_" + myName);
    } catch {}
    location.reload();
};

// ──────────────────────────────────────────────────────────────────────────────
//   INIT
// ──────────────────────────────────────────────────────────────────────────────

(function init() {
    const savedName = lsGet("veriu_name", "");
    const savedRoom = lsGet("veriu_room", "");

    if (savedName) {
        myName = savedName;
        nameInput.value = savedName;
    }
    if (savedRoom) {
        roomInput.value = savedRoom;
    }

    // URL-room auto-detect
    const params = new URLSearchParams(window.location.search);
    const urlRoom = params.get("room");
    if (urlRoom) {
        roomInput.value = urlRoom;
        lsSet("veriu_room", urlRoom);
    }

    showJoinScreen();
})();

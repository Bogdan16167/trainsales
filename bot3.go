{\rtf1\ansi\ansicpg1251\cocoartf2908
\cocoatextscaling0\cocoaplatform0{\fonttbl\f0\fswiss\fcharset0 Helvetica;}
{\colortbl;\red255\green255\blue255;}
{\*\expandedcolortbl;;}
\paperw11900\paperh16840\margl1440\margr1440\vieww13440\viewh10200\viewkind0
\pard\tx566\tx1133\tx1700\tx2267\tx2834\tx3401\tx3968\tx4535\tx5102\tx5669\tx6236\tx6803\pardirnatural\partightenfactor0

\f0\fs28 \cf0 package bot\
\
import (\
	"Trainsales/internal/worker"\
	"bytes"\
	"encoding/json"\
	"fmt"\
	"log"\
	"net/http"\
	"net/url"\
	"strings"\
	"sync"\
	"time"\
)\
\
// \uc0\u1057 \u1090 \u1088 \u1091 \u1082 \u1090 \u1091 \u1088 \u1099  \u1076 \u1083 \u1103  \u1087 \u1086 \u1083 \u1091 \u1095 \u1077 \u1085 \u1080 \u1103  \u1089 \u1086 \u1086 \u1073 \u1097 \u1077 \u1085 \u1080 \u1081  \u1086 \u1090  Telegram\
type Update struct \{\
	UpdateID int     `json:"update_id"`\
	Message  Message `json:"message"`\
\}\
\
type Message struct \{\
	Chat Chat   `json:"chat"`\
	Text string `json:"text"`\
\}\
\
type Chat struct \{\
	ID int64 `json:"id"`\
\}\
\
type Bot struct \{\
	token     string\
	client    *http.Client\
	worker    *worker.Worker\
	offset    int\
	// \uc0\u1061 \u1088 \u1072 \u1085 \u1080 \u1084  \u1089 \u1086 \u1089 \u1090 \u1086 \u1103 \u1085 \u1080 \u1077  \u1076 \u1080 \u1072 \u1083 \u1086 \u1075 \u1072  \u1076 \u1083 \u1103  \u1082 \u1072 \u1078 \u1076 \u1086 \u1075 \u1086  \u1095 \u1072 \u1090 \u1072 \
	states    map[int64]*UserState\
	stateMu   sync.RWMutex\
\}\
\
type UserState struct \{\
	Step string // "await_from", "await_to", "await_date"\
	From string\
	To   string\
\}\
\
func NewBot(token string, w *worker.Worker) *Bot \{\
	return &Bot\{\
		token:  token,\
		client: &http.Client\{Timeout: 60 * time.Second\},\
		worker: w,\
		states: make(map[int64]*UserState),\
	\}\
\}\
\
// \uc0\u1047 \u1072 \u1087 \u1091 \u1089 \u1082  \u1087 \u1088 \u1086 \u1089 \u1083 \u1091 \u1096 \u1080 \u1074 \u1072 \u1085 \u1080 \u1103  \u1089 \u1086 \u1086 \u1073 \u1097 \u1077 \u1085 \u1080 \u1081  (Long Polling)\
func (b *Bot) Start(ctxDone chan struct\{\}) \{\
	log.Println("[Telegram Bot] \uc0\u1047 \u1072 \u1087 \u1091 \u1097 \u1077 \u1085  \u1087 \u1088 \u1080 \u1077 \u1084  \u1089 \u1086 \u1086 \u1073 \u1097 \u1077 \u1085 \u1080 \u1081 ...")\
	for \{\
		select \{\
		case <-ctxDone:\
			return\
		default:\
			b.pollUpdates()\
		\}\
	\}\
\}\
\
func (b *Bot) pollUpdates() \{\
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/getUpdates?timeout=30&offset=%d", b.token, b.offset)\
	resp, err := b.client.Get(endpoint)\
	if err != nil \{\
		time.Sleep(3 * time.Second)\
		return\
	\}\
	defer resp.Body.Close()\
\
	var result struct \{\
		Ok     bool     `json:"ok"`\
		Result []Update `json:"result"`\
	\}\
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil \{\
		return\
	\}\
\
	for _, update := range result.Result \{\
		b.offset = update.UpdateID + 1\
		if update.Message.Text != "" \{\
			b.handleMessage(update.Message.Chat.ID, update.Message.Text)\
		\}\
	\}\
\}\
\
func (b *Bot) handleMessage(chatID int64, text string) \{\
	text = strings.TrimSpace(text)\
	lowerText := strings.ToLower(text)\
\
	// \uc0\u1050 \u1086 \u1084 \u1072 \u1085 \u1076 \u1072  \u1087 \u1077 \u1088 \u1077 \u1079 \u1072 \u1087 \u1091 \u1089 \u1082 \u1072 \
	if lowerText == "/start" || lowerText == "\uc0\u1086 \u1090 \u1084 \u1077 \u1085 \u1072 " \{\
		b.stateMu.Lock()\
		b.states[chatID] = &UserState\{Step: "await_from"\}\
		b.stateMu.Unlock()\
		b.sendMessage(chatID, "\uc0\u55357 \u56966  \u1055 \u1088 \u1080 \u1074 \u1077 \u1090 ! \u1071  \u1087 \u1086 \u1084 \u1086 \u1075 \u1091  \u1085 \u1072 \u1081 \u1090 \u1080  \u1073 \u1080 \u1083 \u1077 \u1090 \u1099 .\\n\\n<b>\u1054 \u1090 \u1082 \u1091 \u1076 \u1072  \u1074 \u1099  \u1093 \u1086 \u1090 \u1080 \u1090 \u1077  \u1087 \u1086 \u1077 \u1093 \u1072 \u1090 \u1100 ?</b> (\u1085 \u1072 \u1087 \u1080 \u1096 \u1080 \u1090 \u1077  \u1075 \u1086 \u1088 \u1086 \u1076 )", nil)\
		return\
	\}\
\
	b.stateMu.Lock()\
	state, exists := b.states[chatID]\
	if !exists \{\
		b.stateMu.Unlock()\
		b.sendMessage(chatID, "\uc0\u1053 \u1072 \u1078 \u1084 \u1080 \u1090 \u1077  /start \u1076 \u1083 \u1103  \u1085 \u1072 \u1095 \u1072 \u1083 \u1072  \u1087 \u1086 \u1080 \u1089 \u1082 \u1072 .", nil)\
		return\
	\}\
	b.stateMu.Unlock()\
\
	switch state.Step \{\
	case "await_from":\
		state.From = text\
		state.Step = "await_to"\
		b.sendMessage(chatID, fmt.Sprintf("\uc0\u1054 \u1090 \u1083 \u1080 \u1095 \u1085 \u1086 , \u1086 \u1090 \u1082 \u1091 \u1076 \u1072 : <b>%s</b>.\\n\\n<b>\u1050 \u1091 \u1076 \u1072  \u1077 \u1076 \u1077 \u1084 ?</b>", text), nil)\
\
	case "await_to":\
		state.To = text\
		state.Step = "await_date"\
		b.sendMessage(chatID, "\uc0\u1055 \u1088 \u1080 \u1085 \u1103 \u1090 \u1086 .\\n\\n<b>\u1042 \u1074 \u1077 \u1076 \u1080 \u1090 \u1077  \u1076 \u1072 \u1090 \u1091  \u1087 \u1086 \u1077 \u1079 \u1076 \u1082 \u1080  \u1074  \u1092 \u1086 \u1088 \u1084 \u1072 \u1090 \u1077  \u1043 \u1043 \u1043 \u1043 -\u1052 \u1052 -\u1044 \u1044 </b> (\u1085 \u1072 \u1087 \u1088 \u1080 \u1084 \u1077 \u1088 , 2026-12-30):", nil)\
\
	case "await_date":\
		if len(text) != 10 || text[4] != '-' || text[7] != '-' \{\
			b.sendMessage(chatID, "\uc0\u10060  \u1053 \u1077 \u1074 \u1077 \u1088 \u1085 \u1099 \u1081  \u1092 \u1086 \u1088 \u1084 \u1072 \u1090 . \u1042 \u1074 \u1077 \u1076 \u1080 \u1090 \u1077  \u1076 \u1072 \u1090 \u1091  \u1082 \u1072 \u1082  <b>\u1043 \u1043 \u1043 \u1043 -\u1052 \u1052 -\u1044 \u1044 </b>:", nil)\
			return\
		\}\
\
		req := worker.Request\{\
			ChatID:         chatID,\
			From:           state.From,\
			To:             state.To,\
			Date:           text,\
			NumberOfPeople: 1, // \uc0\u1055 \u1086  \u1091 \u1084 \u1086 \u1083 \u1095 \u1072 \u1085 \u1080 \u1102  1 \u1087 \u1072 \u1089 \u1089 \u1072 \u1078 \u1080 \u1088 \
		\}\
\
		id, err := b.worker.AddRequest(req)\
		if err != nil \{\
			b.sendMessage(chatID, "\uc0\u10060  \u1054 \u1096 \u1080 \u1073 \u1082 \u1072  \u1073 \u1072 \u1079 \u1099  \u1076 \u1072 \u1085 \u1085 \u1099 \u1093 . \u1055 \u1086 \u1087 \u1088 \u1086 \u1073 \u1091 \u1081 \u1090 \u1077  \u1087 \u1086 \u1079 \u1078 \u1077 .", nil)\
			log.Printf("\uc0\u1054 \u1096 \u1080 \u1073 \u1082 \u1072  \u1076 \u1086 \u1073 \u1072 \u1074 \u1083 \u1077 \u1085 \u1080 \u1103  \u1079 \u1072 \u1103 \u1074 \u1082 \u1080 : %v", err)\
			return\
		\}\
\
		// \uc0\u1057 \u1073 \u1088 \u1072 \u1089 \u1099 \u1074 \u1072 \u1077 \u1084  \u1089 \u1086 \u1089 \u1090 \u1086 \u1103 \u1085 \u1080 \u1077 \
		b.stateMu.Lock()\
		delete(b.states, chatID)\
		b.stateMu.Unlock()\
\
		msg := fmt.Sprintf("\uc0\u9989  <b>\u1047 \u1072 \u1103 \u1074 \u1082 \u1072  #%d \u1089 \u1086 \u1079 \u1076 \u1072 \u1085 \u1072 !</b>\\n\u1052 \u1072 \u1088 \u1096 \u1088 \u1091 \u1090 : %s \u8594  %s\\n\u1044 \u1072 \u1090 \u1072 : %s\\n\\n\u1071  \u1087 \u1088 \u1086 \u1074 \u1077 \u1088 \u1102  \u1073 \u1080 \u1083 \u1077 \u1090 \u1099  \u1074  \u1073 \u1083 \u1080 \u1078 \u1072 \u1081 \u1096 \u1080 \u1077  2 \u1084 \u1080 \u1085 \u1091 \u1090 \u1099  \u1080  \u1087 \u1088 \u1080 \u1096 \u1083 \u1102  \u1080 \u1093  \u1074 \u1072 \u1084 , \u1077 \u1089 \u1083 \u1080  \u1086 \u1085 \u1080  \u1087 \u1086 \u1103 \u1074 \u1103 \u1090 \u1089 \u1103  \u1074  \u1087 \u1088 \u1086 \u1076 \u1072 \u1078 \u1077 .", id, req.From, req.To, req.Date)\
		b.sendMessage(chatID, msg, nil)\
	\}\
\}\
\
type InlineKeyboardButton struct \{\
	Text string `json:"text"`\
	URL  string `json:"url"`\
\}\
\
type ReplyMarkup struct \{\
	InlineKeyboard [][]InlineKeyboardButton `json:"inline_keyboard"`\
\}\
\
func (b *Bot) sendMessage(chatID int64, text string, markup *ReplyMarkup) \{\
	payload := map[string]interface\{\}\{\
		"chat_id":    chatID,\
		"text":       text,\
		"parse_mode": "HTML",\
	\}\
	if markup != nil \{\
		payload["reply_markup"] = markup\
	\}\
\
	body, _ := json.Marshal(payload)\
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", b.token)\
	resp, err := b.client.Post(endpoint, "application/json", bytes.NewReader(body))\
	if err == nil \{\
		resp.Body.Close()\
	\}\
\}}
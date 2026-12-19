package telegram

type tgJob struct {
	msg *tgMessage
	cb  *tgCallbackQuery
}

type tgUpdate struct {
	UpdateID      int64            `json:"update_id"`
	Message       *tgMessage       `json:"message"`
	CallbackQuery *tgCallbackQuery `json:"callback_query"`
}

type tgCallbackQuery struct {
	ID      string     `json:"id"`
	From    *tgUser    `json:"from"`
	Message *tgMessage `json:"message"`
	Data    string     `json:"data"`
}

type tgEntity struct {
	Type   string `json:"type"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
	URL    string `json:"url,omitempty"`
}

type tgDocument struct {
	FileID   string `json:"file_id"`
	FileName string `json:"file_name"`
	MimeType string `json:"mime_type"`
	FileSize int    `json:"file_size"`
}

type tgMessage struct {
	MessageID       int64       `json:"message_id"`
	From            *tgUser     `json:"from"`
	Chat            tgChat      `json:"chat"`
	Text            string      `json:"text"`
	Caption         string      `json:"caption"`
	Entities        []tgEntity  `json:"entities"`
	CaptionEntities []tgEntity  `json:"caption_entities"`
	Photo           []tgPhoto   `json:"photo"`
	Document        *tgDocument `json:"document"`
}

type tgUser struct {
	ID int64 `json:"id"`
}

type tgChat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

type tgPhoto struct {
	FileID   string `json:"file_id"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	FileSize int    `json:"file_size"`
}

type tgInlineButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data,omitempty"`
	URL          string `json:"url,omitempty"`
}

type tgInlineKeyboard struct {
	InlineKeyboard [][]tgInlineButton `json:"inline_keyboard"`
}

type tgBotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

type spaceCandidate struct {
	rawToken string
	value    string
}

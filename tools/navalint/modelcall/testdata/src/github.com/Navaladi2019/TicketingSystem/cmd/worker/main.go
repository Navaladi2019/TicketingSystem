package main

import (
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/openaicompat"
)

func main() {
	var p model.Provider = openaicompat.Adapter{}
	_ = p.Chat(model.ChatRequest{}) // want `model call outside internal/ai/agent`
}

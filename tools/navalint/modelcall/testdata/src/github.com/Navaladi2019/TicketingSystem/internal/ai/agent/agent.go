package agent

import (
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/openaicompat"
)

func ask() { _ = openaicompat.Adapter{}.Chat(model.ChatRequest{}) }

package sub

import "github.com/Navaladi2019/TicketingSystem/internal/ai/model"

func ask(p model.Provider) { _ = p.Chat(model.ChatRequest{}) } // want `model call outside internal/ai/agent`

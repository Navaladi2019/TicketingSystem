package contracttest

import "github.com/Navaladi2019/TicketingSystem/internal/ai/model"

func Run(p model.Provider) { _ = p.Chat(model.ChatRequest{}) }

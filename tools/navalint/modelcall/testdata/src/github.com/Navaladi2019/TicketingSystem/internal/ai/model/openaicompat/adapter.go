package openaicompat

import "github.com/Navaladi2019/TicketingSystem/internal/ai/model"

type Adapter struct{}

func (Adapter) Chat(model.ChatRequest) error { return nil }

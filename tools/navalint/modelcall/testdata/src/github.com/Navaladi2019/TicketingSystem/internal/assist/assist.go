package assist

import (
	"github.com/Navaladi2019/TicketingSystem/internal/ai/a2a" // want `import of a model adapter outside`
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	_ "github.com/Navaladi2019/TicketingSystem/internal/ai/model/openaicompat" // want `import of a model adapter outside`
)

type room struct{}

func (room) Chat(string) error { return nil }

type wrapped struct{ model.Provider }

func ask(p model.Provider, w wrapped, a a2a.Adapter) {
	_ = p.Chat(model.ChatRequest{}) // want `model call outside internal/ai/agent`
	_ = w.Chat(model.ChatRequest{}) // want `model call outside internal/ai/agent`
	_ = a.Chat(model.ChatRequest{}) // want `model call outside internal/ai/agent`
	send := p.Chat                  // want `model call outside internal/ai/agent`
	_ = send
	_ = room{}.Chat("hello")
}

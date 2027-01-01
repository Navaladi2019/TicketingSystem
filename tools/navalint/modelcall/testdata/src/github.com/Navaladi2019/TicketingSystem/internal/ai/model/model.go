package model

type ChatRequest struct{}

type Provider interface {
	Chat(req ChatRequest) error
}

package model

// EstimateInputTokens estimates the request's input tokens.
func (r ChatRequest) EstimateInputTokens() int { return 0 }

// Validate checks the request.
func (r ChatRequest) Validate() error { return nil }

// CheckResponse checks the response against the request.
func (r ChatRequest) CheckResponse(ChatResponse) error { return nil }

// Cost is the price of a call.
func (p Price) Cost(_, _ int64) int64 { return 0 }

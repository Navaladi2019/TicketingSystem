package fake

import "net/http"

// Report is the state of a Server's script.
type Report struct {
	// Remaining is the number of steps not yet played.
	Remaining int `json:"remaining"`
	// Unexpected says why each refused request was refused.
	Unexpected []string `json:"unexpected"`
}

// Server is the fake over HTTP.
type Server struct{}

// NewServer returns a Server.
func NewServer(...Step) *Server { return &Server{} }

// Report returns the script's state.
func (s *Server) Report() Report { return Report{} }

func (s *Server) ServeHTTP(http.ResponseWriter, *http.Request) {}

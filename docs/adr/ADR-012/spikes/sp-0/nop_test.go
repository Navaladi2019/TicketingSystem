package spike

import "log/slog"

func nopSlog() *slog.Logger { return slog.New(slog.DiscardHandler) }

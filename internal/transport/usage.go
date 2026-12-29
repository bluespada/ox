package transport

import (
	pb "github.com/bluespada/ox/internal/protobuf/v1"
	"github.com/bluespada/ox/internal/protocol"
)

// usageToProto converts a protocol Usage to its wire form.
func usageToProto(u protocol.Usage) *pb.Usage {
	out := &pb.Usage{
		Input:       int64(u.Input),
		Output:      int64(u.Output),
		CacheRead:   int64(u.CacheRead),
		CacheWrite:  int64(u.CacheWrite),
		TotalTokens: int64(u.TotalTokens),
	}
	if u.Cost != nil {
		out.Cost = &pb.UsageCost{
			Input:      u.Cost.Input,
			Output:     u.Cost.Output,
			CacheRead:  u.Cost.CacheRead,
			CacheWrite: u.Cost.CacheWrite,
			Total:      u.Cost.Total,
		}
	}
	return out
}

// usageFromProto converts the wire Usage back to the Go type.
func usageFromProto(u *pb.Usage) protocol.Usage {
	if u == nil {
		return protocol.Usage{}
	}
	out := protocol.Usage{
		Input:       int(u.GetInput()),
		Output:      int(u.GetOutput()),
		CacheRead:   int(u.GetCacheRead()),
		CacheWrite:  int(u.GetCacheWrite()),
		TotalTokens: int(u.GetTotalTokens()),
	}
	if cost := u.GetCost(); cost != nil {
		out.Cost = &protocol.Cost{
			Input:      cost.GetInput(),
			Output:     cost.GetOutput(),
			CacheRead:  cost.GetCacheRead(),
			CacheWrite: cost.GetCacheWrite(),
			Total:      cost.GetTotal(),
		}
	}
	return out
}

// usageStateToProto converts a protocol UsageState to its wire form.
func usageStateToProto(s protocol.UsageState) *pb.UsageState {
	return &pb.UsageState{
		Session:       usageToProto(s.Session),
		Turn:          usageToProto(s.Turn),
		ContextUsed:   int64(s.ContextUsed),
		ContextWindow: int64(s.ContextWindow),
		Turns:         int64(s.Turns),
		Cwd:           s.CWD,
	}
}

// usageStateFromProto converts the wire UsageState back to the Go type.
func usageStateFromProto(s *pb.UsageState) protocol.UsageState {
	if s == nil {
		return protocol.UsageState{}
	}
	return protocol.UsageState{
		Session:       usageFromProto(s.GetSession()),
		Turn:          usageFromProto(s.GetTurn()),
		ContextUsed:   int(s.GetContextUsed()),
		ContextWindow: int(s.GetContextWindow()),
		Turns:         int(s.GetTurns()),
		CWD:           s.GetCwd(),
	}
}

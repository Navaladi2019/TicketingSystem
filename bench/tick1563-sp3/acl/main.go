//go:build perf

// Prints authz.CompileRead's predicate over the records alias r for one of
// SP-3's two readers (TICK-1654), arguments written as literals, so psql and
// pgbench run the predicate the product runs. Bench only.
//
//	acl <tenant number> <admin|limited>
package main

import (
	"crypto/md5" //nolint:gosec // the seed's ids are md5, no secret
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

func id(s string) uuid.UUID { return uuid.UUID(md5.Sum([]byte(s))) } //nolint:gosec // see the import

func main() {
	if len(os.Args) != 3 {
		fail("usage: acl <tenant number> <admin|limited>")
	}
	k := os.Args[1]
	group := func(g int) uuid.UUID { return id(k + "/g/" + strconv.Itoa(g)) }
	read := []string{authz.OpRead}
	pol := &authz.Policy{Version: 1, EntityType: "ticket", Document: authz.ConvertFormat1([]authz.Rule{
		{ID: "admins", Ops: read, Who: authz.Subject{Groups: []uuid.UUID{group(0)}}},
		{ID: "team", Ops: read, Who: authz.Subject{Groups: teams(group)}, Where: []authz.Cond{
			{Column: "assignment_group_id", Op: authz.CondIn, Caller: authz.CallerMyGroups},
		}},
		{ID: "own", Ops: read, Who: authz.Subject{Requester: true, Assignee: true, Shared: true}},
	})}
	p := identity.Principal{TenantID: id("t" + k), Kind: identity.PrincipalKindUser}
	switch os.Args[2] {
	case "admin":
		p.PrincipalID, p.Groups = id(k+"/p/1"), []uuid.UUID{group(0), group(2)}
	case "limited": // team 3: 2% of the records, plus their own
		p.PrincipalID, p.Groups = id(k+"/p/2"), []uuid.UUID{group(3)}
	default:
		fail("unknown reader " + os.Args[2])
	}
	sql, args := authz.CompileRead(pol, p, "r", 0)
	for i := len(args); i > 0; i-- { // from the last, so $1 does not match in $10
		sql = strings.ReplaceAll(sql, "$"+strconv.Itoa(i), literal(args[i-1]))
	}
	if sql == "false" || strings.Contains(sql, "$") {
		fail("no usable predicate: " + sql)
	}
	fmt.Println(sql)
}

func teams(group func(int) uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, 0, 50)
	for g := 1; g <= 50; g++ {
		out = append(out, group(g))
	}
	return out
}

func literal(a any) string {
	switch v := a.(type) {
	case uuid.UUID:
		return "'" + v.String() + "'"
	case []string:
		return "'{" + strings.Join(v, ",") + "}'"
	default:
		fail(fmt.Sprintf("unexpected argument %T", a))
		return ""
	}
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "acl: "+msg)
	os.Exit(1)
}

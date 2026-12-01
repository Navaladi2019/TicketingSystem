package authz

// OpInternal is the ACL op that lets a rule's subject read and add work notes
// (D-3-22). THROWAWAY (TICK-905): TICK-902 defines it with the op in Go and
// SQL. Delete this file when rebasing onto its tables commit.
const OpInternal = "internal"

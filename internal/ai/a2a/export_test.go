package a2a

// NewForTest is New with an outbound client of the test's choice, so that a
// test server on loopback can be reached.
var NewForTest = newAdapter

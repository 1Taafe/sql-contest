package sandbox

import "testing"

func TestPostgresWriterRolesArePerSchemaAndSlot(t *testing.T) {
	e := &pgEngine{writerUser: "contest_writer", slots: 2}
	first := e.writerRole(1, 1)
	second := e.writerRole(1, 2)
	other := e.writerRole(2, 1)
	if first != "contest_writer_1_1" || second != "contest_writer_1_2" || other != "contest_writer_2_1" {
		t.Fatalf("roles: %q %q %q", first, second, other)
	}
	if first == other || first == second || second == other {
		t.Fatal("writer roles collide")
	}
	p1 := e.writerPassword(1, 1)
	p2 := e.writerPassword(1, 1)
	pOther := e.writerPassword(2, 1)
	if p1 == "" || p1 != p2 {
		t.Fatal("password is not stable for one copy")
	}
	if p1 == pOther {
		t.Fatal("different copies share a password")
	}
}

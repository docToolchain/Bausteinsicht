package dsl

import (
	"errors"
	"testing"
)

func TestTokenizeSkipsACharacterNoTokenStartsWith(t *testing.T) {
	toks, err := Tokenize("a @ b", testIdentStart, testScanIdent)
	if err != nil {
		t.Fatal(err)
	}
	if len(toks) != 3 || toks[0].Val != "a" || toks[1].Val != "b" {
		t.Errorf("the @ is skipped: %+v", toks)
	}
}

func TestParseOneStmtOfArrowsBlocksAndTheEnd(t *testing.T) {
	toks, err := Tokenize("-> target \"label\" { x }\n{ y }\n", testIdentStart, testScanIdent)
	if err != nil {
		t.Fatal(err)
	}
	stmts, err := ParseAllStmts(&Parser{Toks: toks})
	if err != nil {
		t.Fatal(err)
	}
	if len(stmts) != 1 || !stmts[0].IsRel || stmts[0].RelTo != "target" || len(stmts[0].Body) != 1 {
		t.Errorf("a relationship without a source, with a body; the lone block yields no statement: %+v", stmts)
	}
	if s, err := ParseOneStmt(&Parser{}); s != nil || err != nil {
		t.Errorf("at the end: %v %v", s, err)
	}
}

func TestBlockParsersPassOnTheErrorOfTheStatementParser(t *testing.T) {
	boom := errors.New("boom")
	failing := func(*Parser) (*Stmt, error) { return nil, boom }
	braces := func() *Parser {
		return &Parser{Toks: []Token{{Kind: LBrace}, {Kind: Ident, Val: "x"}, {Kind: RBrace}, {Kind: EOF}}}
	}
	if _, err := braces().ParseBlock(failing); !errors.Is(err, boom) {
		t.Errorf("ParseBlock: %v", err)
	}
	if err := braces().OptBlock(&Stmt{}, failing); !errors.Is(err, boom) {
		t.Errorf("OptBlock: %v", err)
	}
	if s, err := braces().FinishStmt(&Stmt{}, failing); s != nil || !errors.Is(err, boom) {
		t.Errorf("FinishStmt: %v %v", s, err)
	}
}

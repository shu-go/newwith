package newwith_test

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/shu-go/gotwant"
	"github.com/shu-go/newwith/slognw"
)

//go:generate newwith --dest=../slognw --file=handleroptions.go --target log/slog.HandlerOptions --fo --fo-prefix=With --fo-type=HandlerFO --builder --builder-type=HandlerBuilder --builder-prefix=With --new log/slog.NewTextHandler --new log/slog.NewJSONHandler --verbose

func TestSLog(t *testing.T) {
	t.Run("FO", func(t *testing.T) {
		buf := bytes.Buffer{}
		l := slog.New(slognw.NewTextHandler(&buf))

		l.Debug("message")
		gotwant.TestExpr(t, buf.String(), buf.String() == "")

		l = slog.New(slognw.NewTextHandler(&buf, slognw.WithAddSource(false), slognw.WithLevel(slog.LevelDebug)))

		buf.Reset()
		l.Debug("message")
		gotwant.TestExpr(t, buf.String(), buf.String() != "")
	})

	t.Run("Builder", func(t *testing.T) {
		buf := bytes.Buffer{}
		l := slog.New(slognw.HandlerBuilder{}.NewJSONHandler(&buf))

		l.Debug("message")
		gotwant.TestExpr(t, buf.String(), buf.String() == "")

		l = slog.New(slognw.HandlerBuilder{}.WithAddSource(true).WithLevel(slog.LevelDebug).NewJSONHandler(&buf))

		buf.Reset()
		l.Debug("message")
		gotwant.TestExpr(t, buf.String(), buf.String() != "")

	})
}

////////////////////////////////////////////////////////////////////////////////

// creates aaa.go here in newwith_test
//go:generate newwith --dest=../newwith_test --file=aaa.go --target .AAA --fo-type=AAAOption --verbose

type AAA struct {
	Field1 string
	Field2 int
	Field3 bool
}

func TestAAA(t *testing.T) {
	a := AAA{}
	Field1("hoge")(&a)
	Field2(123)(&a)
	Field3(true)(&a)
	gotwant.Test(t, a, AAA{Field1: "hoge", Field2: 123, Field3: true})

}

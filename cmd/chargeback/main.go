// Command chargeback walks four card disputes through the lifecycle and
// prints who acted, the money that moved and where each one ended.
//
//	chargeback          the four cases
//	chargeback codes    the known reason codes
package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/victorcondackdev/chargeback-go/dispute"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "chargeback:", err)
		os.Exit(1)
	}
}

func brl(c int64) string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	return fmt.Sprintf("%sR$ %d,%02d", sign, c/100, c%100)
}

func run(args []string, w io.Writer) error {
	if len(args) > 0 && args[0] == "codes" {
		for _, r := range dispute.Reasons() {
			fmt.Fprintf(w, "%-10s %-5s %-17s %s\n", r.Network, r.Code, r.Category, r.Description)
		}
		return nil
	}
	if len(args) > 0 {
		return fmt.Errorf("usage: chargeback [codes]")
	}
	p := dispute.Illustrative()
	t0 := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	d := func(n int) time.Time { return t0.Add(time.Duration(n) * 24 * time.Hour) }
	tx := dispute.Transaction{ID: "TX1", Merchant: "Loja Exemplo", Amount: 300_00, At: t0}

	fmt.Fprintln(w, "== 1. fraude em compra online sem 3-D Secure: o lojista aceita ==")
	c1, err := dispute.Open(p, "CB-1", tx, "10.4", 300_00, d(10))
	if err != nil {
		return err
	}
	if err := c1.Accept(dispute.Acquirer, d(12)); err != nil {
		return err
	}
	show(w, c1)

	fmt.Fprintln(w, "\n== 2. a mesma fraude, mas a compra foi autenticada com 3-D Secure ==")
	auth := tx
	auth.ThreeDS = true
	_, err = dispute.Open(p, "CB-2", auth, "10.4", 300_00, d(10))
	fmt.Fprintf(w, "contestação recusada na abertura: %v\n", err)
	fmt.Fprintf(w, "responsável pela perda: %s\n", dispute.FraudLiability(auth))

	fmt.Fprintln(w, "\n== 3. \"não recebi\": o lojista prova a entrega e vai até a arbitragem ==")
	c3, err := dispute.Open(p, "CB-3", tx, "13.1", 300_00, d(10))
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "evidências sugeridas: %s\n", strings.Join(dispute.Evidence(c3.Reason.Category), "; "))
	steps := []error{
		c3.Represent(d(20), 300_00, "comprovante de entrega assinado", "rastreio dos Correios"),
		c3.PreArbitrate(d(30), "portador declara que a assinatura não é dele"),
		c3.Decline(d(35), "entrega no endereço de cobrança, documento conferido"),
		c3.Arbitrate(d(40)),
		c3.Rule(d(60), dispute.Acquirer, "evidência de entrega suficiente"),
	}
	for _, e := range steps {
		if e != nil {
			return e
		}
	}
	show(w, c3)

	fmt.Fprintln(w, "\n== 4. valor incorreto: o lojista contesta só a parte devida e o emissor não responde ==")
	c4, err := dispute.Open(p, "CB-4", tx, "12.5", 300_00, d(10))
	if err != nil {
		return err
	}
	if err := c4.Represent(d(15), 180_00, "comanda com o valor correto de R$ 180,00"); err != nil {
		return err
	}
	c4.Tick(d(60))
	show(w, c4)
	return nil
}

func show(w io.Writer, c *dispute.Dispute) {
	for _, s := range c.History {
		line := fmt.Sprintf("%s  %-8s %-13s -> %-16s", s.At.Format("02/01"), s.By, s.Action, s.Stage)
		if s.Amount > 0 {
			line += " " + brl(s.Amount)
		}
		if len(s.Evidence) > 0 {
			line += "  [" + strings.Join(s.Evidence, "; ") + "]"
		}
		if s.Note != "" {
			line += "  " + s.Note
		}
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
	fmt.Fprintln(w, c)
	var parts []string
	for _, a := range []string{"cardholder", "merchant", "issuer", "acquirer", "network"} {
		if v := c.Balance(a); v != 0 {
			parts = append(parts, fmt.Sprintf("%s %s", a, brl(v)))
		}
	}
	fmt.Fprintln(w, "saldo final: "+strings.Join(parts, " · "))
}

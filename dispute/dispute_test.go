package dispute

import (
	"errors"
	"math/rand"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)

func days(n int) time.Time { return t0.Add(time.Duration(n) * day) }

func sale() Transaction {
	return Transaction{ID: "TX1", Merchant: "Loja Exemplo", Amount: 300_00, At: t0}
}

func open(t *testing.T, code string, amount int64) *Dispute {
	t.Helper()
	d, err := Open(Illustrative(), "CB1", sale(), code, amount, days(10))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func zeroSum(t *testing.T, d *Dispute) {
	t.Helper()
	var sum int64
	for _, p := range d.Postings {
		sum += p.Amount
	}
	if sum != 0 {
		t.Fatalf("postings add up to %d", sum)
	}
}

func TestMerchantAcceptsFraud(t *testing.T) {
	d := open(t, "10.4", 300_00)
	if d.Stage != Chargeback || d.Awaiting != Acquirer || !d.Deadline.Equal(days(40)) {
		t.Fatalf("%+v", d)
	}
	if err := d.Accept(Acquirer, days(12)); err != nil {
		t.Fatal(err)
	}
	if d.Stage != Closed || d.Winner != Issuer || d.Balance("cardholder") != 300_00 || d.Balance("merchant") != -315_00 || d.Balance("network") != 15_00 {
		t.Fatalf("%s: %+v", d, d.Postings)
	}
	zeroSum(t, d)
	if err := d.Accept(Acquirer, days(13)); !errors.Is(err, ErrStage) {
		t.Fatal(err)
	}
}

func TestFullPathToArbitrationMerchantWins(t *testing.T) {
	d := open(t, "13.1", 300_00)
	if err := d.Represent(days(20), 300_00); !errors.Is(err, ErrEvidence) {
		t.Fatal(err)
	}
	if err := d.Represent(days(20), 300_00, "comprovante de entrega assinado"); err != nil {
		t.Fatal(err)
	}
	if d.Balance("cardholder") != 0 || d.Awaiting != Issuer {
		t.Fatalf("%+v", d)
	}
	if err := d.Decline(days(21), ""); !errors.Is(err, ErrStage) {
		t.Fatal(err)
	}
	if err := d.PreArbitrate(days(30), "assinatura não é do portador"); err != nil {
		t.Fatal(err)
	}
	if d.Balance("cardholder") != 300_00 {
		t.Fatal("pre-arb did not move the money back")
	}
	if err := d.Accept(Issuer, days(31)); !errors.Is(err, ErrStage) {
		t.Fatal(err)
	}
	if err := d.Decline(days(35), "entrega no endereço cadastrado"); err != nil {
		t.Fatal(err)
	}
	if err := d.Rule(days(36), Acquirer, ""); !errors.Is(err, ErrStage) {
		t.Fatal(err)
	}
	if err := d.Arbitrate(days(40)); err != nil {
		t.Fatal(err)
	}
	if d.Tick(days(400)) {
		t.Fatal("arbitration has no deadline")
	}
	if err := d.Rule(days(60), Network, ""); !errors.Is(err, ErrTurn) {
		t.Fatal(err)
	}
	if err := d.Rule(days(60), Acquirer, "evidência suficiente"); err != nil {
		t.Fatal(err)
	}
	if d.Winner != Acquirer || d.Balance("cardholder") != 0 || d.Balance("merchant") != -15_00 || d.Balance("issuer") != -500_00 || d.Balance("network") != 515_00 {
		t.Fatalf("%s %+v", d, d.Postings)
	}
	zeroSum(t, d)
	if len(d.History) != 6 || d.History[5].Stage != Closed || !strings.Contains(d.String(), "merchant wins") {
		t.Fatalf("%+v", d.History)
	}
}

func TestArbitrationIssuerWins(t *testing.T) {
	d := open(t, "4853", 200_00)
	d.Represent(days(11), 200_00, "termos aceitos")
	d.PreArbitrate(days(12), "cancelamento dentro do prazo")
	d.Decline(days(13), "")
	d.Arbitrate(days(14))
	if err := d.Rule(days(30), Issuer, ""); err != nil {
		t.Fatal(err)
	}
	if d.Balance("cardholder") != 200_00 || d.Balance("acquirer") != -500_00 || d.Balance("merchant") != -215_00 {
		t.Fatalf("%+v", d.Postings)
	}
	zeroSum(t, d)
}

func TestPartialRepresentment(t *testing.T) {
	d := open(t, "12.5", 300_00) // charged 300, should have been 180
	if err := d.Represent(days(11), 301_00, "x"); !errors.Is(err, ErrAmount) {
		t.Fatal(err)
	}
	if err := d.Represent(days(11), 180_00, "comanda com o valor correto"); err != nil {
		t.Fatal(err)
	}
	if err := d.Accept(Issuer, days(15)); err != nil {
		t.Fatal(err)
	}
	if d.Winner != Acquirer || d.Balance("cardholder") != 120_00 || d.Balance("merchant") != -135_00 {
		t.Fatalf("%+v", d.Postings)
	}
	zeroSum(t, d)
}

func TestLapses(t *testing.T) {
	d := open(t, "13.1", 300_00)
	if d.Tick(days(40)) {
		t.Fatal("lapsed on the deadline day")
	}
	if !d.Tick(days(41)) || d.Winner != Issuer || !d.ClosedAt.Equal(days(40)) {
		t.Fatalf("%+v", d)
	}
	if err := d.Represent(days(41), 300_00, "x"); !errors.Is(err, ErrStage) {
		t.Fatal(err)
	}

	d = open(t, "13.1", 300_00)
	if err := d.Represent(days(41), 300_00, "x"); !errors.Is(err, ErrDeadline) {
		t.Fatal(err)
	}
	d.Represent(days(20), 300_00, "x")
	if !d.Tick(days(60)) || d.Winner != Acquirer || d.Balance("cardholder") != 0 {
		t.Fatalf("issuer lapse: %+v", d)
	}

	d = open(t, "13.1", 300_00)
	d.Represent(days(20), 300_00, "x")
	d.PreArbitrate(days(21), "y")
	if !d.Tick(days(60)) || d.Winner != Issuer || d.Balance("cardholder") != 300_00 {
		t.Fatalf("acquirer lapse at pre-arb: %+v", d)
	}

	d = open(t, "13.1", 300_00)
	d.Represent(days(20), 300_00, "x")
	d.PreArbitrate(days(21), "y")
	d.Decline(days(22), "")
	if err := d.Arbitrate(days(33)); !errors.Is(err, ErrDeadline) {
		t.Fatal(err)
	}
	if !d.Tick(days(33)) || d.Winner != Acquirer || d.Balance("issuer") != 0 {
		t.Fatalf("issuer lapse after decline: %+v", d)
	}
}

func TestOpenRules(t *testing.T) {
	p := Illustrative()
	tx := sale()
	if _, err := Open(p, "x", tx, "99.9", 1, days(1)); !errors.Is(err, ErrUnknownReason) {
		t.Fatal(err)
	}
	if _, err := Open(p, "x", tx, "13.1", 300_01, days(1)); !errors.Is(err, ErrAmount) {
		t.Fatal(err)
	}
	tx.Refunded = 100_00
	if _, err := Open(p, "x", tx, "13.1", 250_00, days(1)); !errors.Is(err, ErrAmount) {
		t.Fatal(err)
	}
	if _, err := Open(p, "x", tx, "13.1", 200_00, days(121)); !errors.Is(err, ErrTooLate) {
		t.Fatal(err)
	}
	if _, err := Open(p, "x", tx, "11.3", 200_00, days(76)); !errors.Is(err, ErrTooLate) {
		t.Fatal("authorization disputes have a shorter window")
	}
	tx.ThreeDS = true
	if _, err := Open(p, "x", tx, "10.4", 200_00, days(1)); !errors.Is(err, ErrLiabilityShift) {
		t.Fatal(err)
	}
	if _, err := Open(p, "x", tx, "13.1", 200_00, days(1)); err != nil {
		t.Fatal("3DS does not stop a consumer dispute")
	}
}

func TestFraudLiability(t *testing.T) {
	for _, c := range []struct {
		tx   Transaction
		want Party
	}{
		{Transaction{}, Acquirer},
		{Transaction{ThreeDS: true}, Issuer},
		{Transaction{CardPresent: true}, Acquirer},
		{Transaction{CardPresent: true, Chip: true}, Issuer},
		{Transaction{CardPresent: true, ThreeDS: true}, Acquirer},
	} {
		if got := FraudLiability(c.tx); got != c.want {
			t.Errorf("%+v: %s", c.tx, got)
		}
	}
}

func TestReasons(t *testing.T) {
	if r, ok := Lookup("4837"); !ok || r.Category != Fraud || r.Network != "mastercard" {
		t.Fatal(r)
	}
	all := Reasons()
	if len(all) != 22 || all[0].Network != "mastercard" || all[len(all)-1].Code != "13.7" {
		t.Fatalf("%d %+v", len(all), all[0])
	}
	for _, c := range []Category{Fraud, Authorization, ProcessingError, ConsumerDispute} {
		if len(Evidence(c)) == 0 {
			t.Errorf("no evidence for %s", c)
		}
	}
}

// Random walks through the state machine: postings always add up to zero,
// the cardholder never ends with more than was charged back, and a closed
// dispute never changes.
func TestRandomWalks(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	for round := 0; round < 2000; round++ {
		amount := int64(1 + rng.Intn(300_00))
		d := open(t, []string{"13.1", "10.4", "12.5", "4853"}[rng.Intn(4)], amount)
		now := 10
		for step := 0; step < 12 && d.Stage != Closed; step++ {
			now += rng.Intn(25)
			at := days(now)
			switch rng.Intn(8) {
			case 0:
				d.Represent(at, 1+rng.Int63n(amount), "x")
			case 1:
				d.Accept(Acquirer, at)
			case 2:
				d.Accept(Issuer, at)
			case 3:
				d.PreArbitrate(at, "y")
			case 4:
				d.Decline(at, "")
			case 5:
				d.Arbitrate(at)
			case 6:
				d.Rule(at, []Party{Issuer, Acquirer}[rng.Intn(2)], "")
			case 7:
				d.Tick(at)
			}
			zeroSum(t, d)
			if c := d.Balance("cardholder"); c < 0 || c > amount {
				t.Fatalf("round %d: cardholder %d of %d", round, c, amount)
			}
		}
		if d.Stage == Closed {
			want := amount
			if d.Winner == Acquirer {
				want = amount - d.Contested
			}
			if d.Balance("cardholder") != want {
				t.Fatalf("round %d: %s cardholder %d, want %d\n%+v", round, d, d.Balance("cardholder"), want, d.History)
			}
			n := len(d.Postings)
			d.Tick(days(999))
			d.Accept(Acquirer, days(999))
			if len(d.Postings) != n {
				t.Fatal("closed dispute changed")
			}
		}
	}
}

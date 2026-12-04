// Package dispute models the card chargeback lifecycle as a state machine:
// first chargeback, representment, pre-arbitration and arbitration, with
// who has to act, by when, what happens when nobody does, and who ends up
// with the money and the fees.
//
//	CHARGEBACK ──represent──▶ REPRESENTMENT ──pre-arb──▶ PRE_ARBITRATION ──decline──▶ PRE_ARB_DECLINED ──arbitrate──▶ ARBITRATION
//	 acquirer                  issuer                     acquirer                     issuer                           network
//	 accept/lapse: cardholder  accept/lapse: merchant     accept/lapse: cardholder     withdraw/lapse: merchant         ruling
//
// The deadlines and fees live in a Profile. The built-in profile is
// illustrative; real ones depend on the network, the region and the reason.
//
// Money is an int64 number of minor units (centavos).
package dispute

import (
	"errors"
	"fmt"
	"time"
)

// Party is who acts on a dispute.
type Party string

// Parties. The issuer acts for the cardholder, the acquirer for the merchant.
const (
	Issuer   Party = "ISSUER"
	Acquirer Party = "ACQUIRER"
	Network  Party = "NETWORK"
)

// Stage is where a dispute is.
type Stage string

// Stages.
const (
	Chargeback     Stage = "CHARGEBACK"
	Representment  Stage = "REPRESENTMENT"
	PreArbitration Stage = "PRE_ARBITRATION"
	PreArbDeclined Stage = "PRE_ARB_DECLINED"
	Arbitration    Stage = "ARBITRATION"
	Closed         Stage = "CLOSED"
)

// Transaction is the purchase being disputed.
type Transaction struct {
	ID          string
	Merchant    string
	Amount      int64
	At          time.Time
	CardPresent bool
	Chip        bool  // chip read at a chip terminal (card present)
	ThreeDS     bool  // fully authenticated with 3-D Secure (card absent)
	Refunded    int64 // already refunded by the merchant
}

// Profile holds a network's deadlines and fees.
type Profile struct {
	Name               string
	FilingDays         map[Category]int // from the transaction date
	RepresentmentDays  int              // acquirer answers the chargeback
	PreArbDays         int              // issuer answers the representment
	PreArbResponseDays int              // acquirer answers the pre-arbitration
	ArbitrationDays    int              // issuer files for arbitration
	ChargebackFee      int64            // charged to the merchant when a chargeback is filed
	ArbitrationFee     int64            // charged to whoever loses the ruling
}

// Illustrative is a made-up but plausible profile for demos and tests.
func Illustrative() Profile {
	return Profile{
		Name:               "illustrative",
		FilingDays:         map[Category]int{Fraud: 120, Authorization: 75, ProcessingError: 120, ConsumerDispute: 120},
		RepresentmentDays:  30,
		PreArbDays:         30,
		PreArbResponseDays: 30,
		ArbitrationDays:    10,
		ChargebackFee:      15_00,
		ArbitrationFee:     500_00,
	}
}

// Posting is a movement of money caused by the dispute. Amount is positive
// when Account receives. The postings of a dispute always add up to zero.
type Posting struct {
	At      time.Time
	Account string // "cardholder", "merchant", "issuer", "acquirer" or "network"
	Amount  int64
	Memo    string
}

// Step is an entry of the dispute's history.
type Step struct {
	At       time.Time
	By       Party
	Action   string
	Stage    Stage // stage after the action
	Amount   int64
	Evidence []string
	Note     string
}

// Dispute is one chargeback case.
type Dispute struct {
	ID        string
	Tx        Transaction
	Reason    Reason
	Amount    int64 // amount charged back
	Contested int64 // part of Amount the merchant is fighting for (after representment)
	Stage     Stage
	Awaiting  Party
	Deadline  time.Time
	OpenedAt  time.Time
	ClosedAt  time.Time
	// Winner of the contested amount once closed: Issuer (cardholder keeps
	// the refund) or Acquirer (merchant keeps the sale).
	Winner   Party
	History  []Step
	Postings []Posting

	profile Profile
}

// Errors.
var (
	ErrUnknownReason  = errors.New("dispute: unknown reason code")
	ErrAmount         = errors.New("dispute: amount exceeds what is left of the transaction")
	ErrTooLate        = errors.New("dispute: filing window has passed")
	ErrLiabilityShift = errors.New("dispute: fraud liability is with the issuer")
	ErrTurn           = errors.New("dispute: not this party's turn")
	ErrStage          = errors.New("dispute: action not allowed at this stage")
	ErrEvidence       = errors.New("dispute: evidence is required")
	ErrDeadline       = errors.New("dispute: deadline has passed")
)

const day = 24 * time.Hour

// FraudLiability says who bears a fraud loss on the transaction: the issuer
// when the merchant authenticated the cardholder (3-D Secure in card-absent,
// chip in card-present), the acquirer's merchant otherwise.
func FraudLiability(tx Transaction) Party {
	if (tx.CardPresent && tx.Chip) || (!tx.CardPresent && tx.ThreeDS) {
		return Issuer
	}
	return Acquirer
}

// Open files a first chargeback. The cardholder is credited provisionally
// and the merchant debited, plus the chargeback fee.
func Open(p Profile, id string, tx Transaction, code string, amount int64, now time.Time) (*Dispute, error) {
	r, ok := Lookup(code)
	if !ok {
		return nil, ErrUnknownReason
	}
	if amount <= 0 || amount > tx.Amount-tx.Refunded {
		return nil, ErrAmount
	}
	if now.After(tx.At.Add(time.Duration(p.FilingDays[r.Category]) * day)) {
		return nil, ErrTooLate
	}
	if r.Category == Fraud && FraudLiability(tx) == Issuer {
		return nil, ErrLiabilityShift
	}
	d := &Dispute{ID: id, Tx: tx, Reason: r, Amount: amount, OpenedAt: now, profile: p}
	d.move(now, "merchant", "cardholder", amount, "chargeback "+r.Code)
	d.move(now, "merchant", "network", p.ChargebackFee, "chargeback fee")
	d.to(Chargeback, Acquirer, now, p.RepresentmentDays)
	d.log(now, Issuer, "chargeback", amount, nil, r.Description)
	return d, nil
}

func (d *Dispute) move(at time.Time, from, to string, amount int64, memo string) {
	if amount == 0 {
		return
	}
	d.Postings = append(d.Postings, Posting{at, from, -amount, memo}, Posting{at, to, amount, memo})
}

func (d *Dispute) to(s Stage, awaiting Party, now time.Time, days int) {
	d.Stage, d.Awaiting, d.Deadline = s, awaiting, now.Add(time.Duration(days)*day)
}

func (d *Dispute) log(at time.Time, by Party, action string, amount int64, evidence []string, note string) {
	d.History = append(d.History, Step{at, by, action, d.Stage, amount, evidence, note})
}

func (d *Dispute) close(now time.Time, winner Party) {
	d.Stage, d.Winner, d.ClosedAt, d.Awaiting, d.Deadline = Closed, winner, now, "", time.Time{}
}

func (d *Dispute) turn(by Party, now time.Time, stages ...Stage) error {
	if d.Stage == Closed {
		return ErrStage
	}
	ok := false
	for _, s := range stages {
		ok = ok || d.Stage == s
	}
	if !ok {
		return ErrStage
	}
	if d.Awaiting != by {
		return ErrTurn
	}
	if now.After(d.Deadline) {
		return ErrDeadline
	}
	return nil
}

// Represent is the acquirer's answer to the chargeback: the merchant fights
// for amount (all of the chargeback or part of it, accepting the rest) and
// is credited back provisionally.
func (d *Dispute) Represent(now time.Time, amount int64, evidence ...string) error {
	if err := d.turn(Acquirer, now, Chargeback); err != nil {
		return err
	}
	if amount <= 0 || amount > d.Amount {
		return ErrAmount
	}
	if len(evidence) == 0 {
		return ErrEvidence
	}
	d.Contested = amount
	d.move(now, "cardholder", "merchant", amount, "representment")
	d.to(Representment, Issuer, now, d.profile.PreArbDays)
	d.log(now, Acquirer, "represent", amount, evidence, "")
	return nil
}

// Accept ends the dispute in favour of the other side: the acquirer accepts
// a chargeback or a pre-arbitration, the issuer accepts a representment or
// gives up after a declined pre-arbitration.
func (d *Dispute) Accept(by Party, now time.Time) error {
	switch by {
	case Acquirer:
		if err := d.turn(Acquirer, now, Chargeback, PreArbitration); err != nil {
			return err
		}
		d.log(now, by, "accept", 0, nil, "")
		d.close(now, Issuer)
	case Issuer:
		if err := d.turn(Issuer, now, Representment, PreArbDeclined); err != nil {
			return err
		}
		d.log(now, by, "accept", 0, nil, "")
		d.close(now, Acquirer)
	default:
		return ErrTurn
	}
	d.History[len(d.History)-1].Stage = Closed
	return nil
}

// PreArbitrate is the issuer's answer to a representment: the cardholder
// still disputes, with new information. The money moves back.
func (d *Dispute) PreArbitrate(now time.Time, evidence ...string) error {
	if err := d.turn(Issuer, now, Representment); err != nil {
		return err
	}
	if len(evidence) == 0 {
		return ErrEvidence
	}
	d.move(now, "merchant", "cardholder", d.Contested, "pre-arbitration")
	d.to(PreArbitration, Acquirer, now, d.profile.PreArbResponseDays)
	d.log(now, Issuer, "pre-arbitrate", d.Contested, evidence, "")
	return nil
}

// Decline is the acquirer refusing the pre-arbitration. The issuer must then
// file for arbitration or let it go.
func (d *Dispute) Decline(now time.Time, note string) error {
	if err := d.turn(Acquirer, now, PreArbitration); err != nil {
		return err
	}
	d.move(now, "cardholder", "merchant", d.Contested, "pre-arbitration declined")
	d.to(PreArbDeclined, Issuer, now, d.profile.ArbitrationDays)
	d.log(now, Acquirer, "decline", d.Contested, nil, note)
	return nil
}

// Arbitrate is the issuer asking the network to rule.
func (d *Dispute) Arbitrate(now time.Time) error {
	if err := d.turn(Issuer, now, PreArbDeclined); err != nil {
		return err
	}
	d.Stage, d.Awaiting, d.Deadline = Arbitration, Network, time.Time{}
	d.log(now, Issuer, "arbitrate", d.Contested, nil, "")
	return nil
}

// Rule is the network's decision. The loser pays the arbitration fee; if
// the issuer wins the contested amount goes back to the cardholder.
func (d *Dispute) Rule(now time.Time, winner Party, note string) error {
	if d.Stage != Arbitration {
		return ErrStage
	}
	if winner != Issuer && winner != Acquirer {
		return ErrTurn
	}
	if winner == Issuer {
		d.move(now, "merchant", "cardholder", d.Contested, "arbitration ruling")
		d.move(now, "acquirer", "network", d.profile.ArbitrationFee, "arbitration fee")
	} else {
		d.move(now, "issuer", "network", d.profile.ArbitrationFee, "arbitration fee")
	}
	d.close(now, winner)
	d.log(now, Network, "rule", d.Contested, nil, note)
	return nil
}

// Tick applies the deadline: when the awaited party did not act in time the
// dispute closes against it. It reports whether the dispute lapsed.
func (d *Dispute) Tick(now time.Time) bool {
	if d.Stage == Closed || d.Stage == Arbitration || !now.After(d.Deadline) {
		return false
	}
	at, awaited := d.Deadline, d.Awaiting
	winner := Issuer
	if awaited == Issuer {
		winner = Acquirer
	}
	d.close(at, winner)
	d.log(at, awaited, "lapse", 0, nil, "no action by the deadline")
	return true
}

// Balance is the net effect of the dispute on an account ("cardholder",
// "merchant", "issuer", "acquirer", "network").
func (d *Dispute) Balance(account string) int64 {
	var v int64
	for _, p := range d.Postings {
		if p.Account == account {
			v += p.Amount
		}
	}
	return v
}

// String summarises the dispute.
func (d *Dispute) String() string {
	s := fmt.Sprintf("%s %s %s (%s) %s", d.ID, d.Reason.Network, d.Reason.Code, d.Reason.Category, d.Stage)
	if d.Stage == Closed {
		who := "cardholder"
		if d.Winner == Acquirer {
			who = "merchant"
		}
		return s + ": " + who + " wins"
	}
	return fmt.Sprintf("%s: waiting for %s until %s", s, d.Awaiting, d.Deadline.Format("2006-01-02"))
}

# chargeback-go

[![CI](https://github.com/victorcondackdev/chargeback-go/actions/workflows/ci.yml/badge.svg)](https://github.com/victorcondackdev/chargeback-go/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/victorcondackdev/chargeback-go.svg)](https://pkg.go.dev/github.com/victorcondackdev/chargeback-go)

The card **chargeback lifecycle** as a state machine: first chargeback,
representment, pre-arbitration and arbitration — who has to act, by when,
what happens when nobody does, and who ends up with the money and the fees.

```
CHARGEBACK ──represent──▶ REPRESENTMENT ──pre-arb──▶ PRE_ARBITRATION ──decline──▶ PRE_ARB_DECLINED ──arbitrate──▶ ARBITRATION
 acquirer                  issuer                     acquirer                     issuer                           network
 accept/lapse: cardholder  accept/lapse: merchant     accept/lapse: cardholder     withdraw/lapse: merchant         ruling
```

Disputes are where an acquirer or a sub-acquirer loses money quietly: a
missed representment deadline is a lost sale, and the back-and-forth of
provisional credits is easy to get wrong in a ledger. This package makes
both explicit and testable.

Standard library only. Go 1.22+.

## Quick start

```sh
go run ./cmd/chargeback          # four worked cases
go run ./cmd/chargeback codes    # the reason code table
```

```
== 3. "não recebi": o lojista prova a entrega e vai até a arbitragem ==
11/10  ISSUER   chargeback    -> CHARGEBACK       R$ 300,00  Merchandise or services not received
21/10  ACQUIRER represent     -> REPRESENTMENT    R$ 300,00  [comprovante de entrega assinado; rastreio dos Correios]
31/10  ISSUER   pre-arbitrate -> PRE_ARBITRATION  R$ 300,00  [portador declara que a assinatura não é dele]
05/11  ACQUIRER decline       -> PRE_ARB_DECLINED R$ 300,00  entrega no endereço de cobrança, documento conferido
10/11  ISSUER   arbitrate     -> ARBITRATION      R$ 300,00
30/11  NETWORK  rule          -> CLOSED           R$ 300,00  evidência de entrega suficiente
CB-3 visa 13.1 (CONSUMER_DISPUTE) CLOSED: merchant wins
saldo final: merchant -R$ 15,00 · issuer -R$ 500,00 · network R$ 515,00
```

## Usage

```go
p := dispute.Illustrative()
d, err := dispute.Open(p, "CB-1", tx, "13.1", 300_00, now) // issuer files
err = d.Represent(now, 300_00, "signed proof of delivery")  // acquirer answers
err = d.PreArbitrate(now, "signature is not the cardholder's")
err = d.Decline(now, "delivered to the billing address")
err = d.Arbitrate(now)
err = d.Rule(now, dispute.Acquirer, "delivery evidence is sufficient")

d.Tick(now)             // closes against whoever missed the deadline
d.Balance("merchant")   // net effect, fees included
d.Postings              // every movement; they always add up to zero
```

What the machine enforces:

- **Turns and stages** — `ErrTurn`, `ErrStage` and `ErrDeadline` instead of silently accepting an out-of-order action.
- **Lapses** — a chargeback nobody answers goes to the cardholder; a representment nobody answers goes to the merchant; arbitration has no clock.
- **Filing window** by category, counted from the transaction date.
- **Fraud liability shift** — a fraud chargeback is refused when the merchant authenticated the cardholder (3-D Secure in card-absent, chip in card-present); consumer disputes are not affected.
- **Partial representment** — the merchant fights for part of the amount and accepts the rest.
- **Money** — provisional credits move at each stage; the loser of a ruling pays the arbitration fee.

A randomised test walks the machine with arbitrary actions and checks,
after every step, that the postings add up to zero, that the cardholder
never holds more than was charged back, and that a closed dispute never
changes.

## Reason codes

`dispute.Lookup("10.4")` returns the network, the category and a
description for a working subset of Visa (10.x fraud, 11.x authorization,
12.x processing errors, 13.x consumer disputes) and Mastercard (4837, 4849,
4870, 4871, 4808, 4834, 4853) codes. `dispute.Evidence(category)` lists what
a representment for that category is usually judged on.

## Scope

A model for study, simulation and tests. `Illustrative()` is a made-up
profile: real deadlines and fees depend on the network, the region and the
reason code, and the networks' rules have conditions this does not try to
reproduce (allocation versus collaboration flows, compelling-evidence
programs, monitoring programs). Put your own numbers in a `Profile`.

Related: [iso8583-go](https://github.com/victorcondackdev/iso8583-go),
[hsm-sim-go](https://github.com/victorcondackdev/hsm-sim-go),
[ledger-go](https://github.com/victorcondackdev/ledger-go).

## License

MIT

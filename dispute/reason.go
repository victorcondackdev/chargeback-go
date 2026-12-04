package dispute

import "sort"

// Category groups reason codes by what is being disputed. The category, not
// the code, drives the rules: how long the issuer has to file, whether a
// liability shift applies and what evidence answers it.
type Category string

// Categories.
const (
	Fraud           Category = "FRAUD"
	Authorization   Category = "AUTHORIZATION"
	ProcessingError Category = "PROCESSING_ERROR"
	ConsumerDispute Category = "CONSUMER_DISPUTE"
)

// Reason is a network reason code.
type Reason struct {
	Network     string
	Code        string
	Category    Category
	Description string
}

// reasons is a working subset of the Visa and Mastercard dispute reason codes.
var reasons = []Reason{
	{"visa", "10.1", Fraud, "EMV liability shift — counterfeit fraud"},
	{"visa", "10.2", Fraud, "EMV liability shift — non-counterfeit fraud"},
	{"visa", "10.3", Fraud, "Other fraud — card-present environment"},
	{"visa", "10.4", Fraud, "Other fraud — card-absent environment"},
	{"visa", "11.1", Authorization, "Card recovery bulletin"},
	{"visa", "11.2", Authorization, "Declined authorization"},
	{"visa", "11.3", Authorization, "No authorization"},
	{"visa", "12.1", ProcessingError, "Late presentment"},
	{"visa", "12.5", ProcessingError, "Incorrect amount"},
	{"visa", "12.6", ProcessingError, "Duplicate processing or paid by other means"},
	{"visa", "13.1", ConsumerDispute, "Merchandise or services not received"},
	{"visa", "13.2", ConsumerDispute, "Cancelled recurring transaction"},
	{"visa", "13.3", ConsumerDispute, "Not as described or defective"},
	{"visa", "13.6", ConsumerDispute, "Credit not processed"},
	{"visa", "13.7", ConsumerDispute, "Cancelled merchandise or services"},
	{"mastercard", "4837", Fraud, "No cardholder authorization"},
	{"mastercard", "4849", Fraud, "Questionable merchant activity"},
	{"mastercard", "4870", Fraud, "Chip liability shift"},
	{"mastercard", "4871", Fraud, "Chip liability shift — lost, stolen or never received"},
	{"mastercard", "4808", Authorization, "Authorization-related chargeback"},
	{"mastercard", "4834", ProcessingError, "Point-of-interaction error"},
	{"mastercard", "4853", ConsumerDispute, "Cardholder dispute"},
}

// Lookup finds a reason code.
func Lookup(code string) (Reason, bool) {
	for _, r := range reasons {
		if r.Code == code {
			return r, true
		}
	}
	return Reason{}, false
}

// Reasons lists the known codes by network and code.
func Reasons() []Reason {
	out := append([]Reason(nil), reasons...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Network != out[j].Network {
			return out[i].Network < out[j].Network
		}
		return out[i].Code < out[j].Code
	})
	return out
}

// Evidence suggests what a merchant should send to answer a dispute of the
// category — the compelling evidence a representment is judged on.
func Evidence(c Category) []string {
	switch c {
	case Fraud:
		return []string{"3-D Secure authentication result", "AVS and CVV match", "device, IP and prior undisputed purchases", "proof of delivery to the cardholder's address"}
	case Authorization:
		return []string{"authorization approval code and date", "proof the transaction was within the approved amount"}
	case ProcessingError:
		return []string{"receipt with the correct amount", "proof the two transactions are distinct", "proof of timely presentment"}
	case ConsumerDispute:
		return []string{"proof of delivery or of service rendered", "terms and cancellation policy accepted at checkout", "communication with the cardholder", "refund already issued"}
	}
	return nil
}

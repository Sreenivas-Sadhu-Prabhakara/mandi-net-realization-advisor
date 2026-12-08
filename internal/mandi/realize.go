package mandi

import (
	"errors"
	"fmt"
	"strings"
)

// Market is one mandi the farmer could take the lot to, with every cost of
// selling there that comes out of the farmer's own pocket. Charges the buyer
// pays do not belong here: in several states the market fee, and in some the
// commission, is levied on the buyer, and entering it would understate the
// farmer's net. Every figure is the farmer's own, because commission, market
// fee and labour rates are set by each state's APMC Act and rules and by the
// market committee — there is no national figure to default to.
type Market struct {
	// Name must match the market name in the price file — "Kolar", "Azadpur".
	Name string `json:"name"`
	ENAM bool   `json:"enam"` // trades on the eNAM platform; informational

	DistanceKm int64 `json:"distanceKm"` // one way, farm gate to market yard
	RoundTrip  bool  `json:"roundTrip"`  // the per-km rate is charged both ways

	FreightPerTrip    Paise `json:"freightPerTrip"`    // a lump sum the vehicle charges per trip
	FreightPerKm      Paise `json:"freightPerKm"`      // per km travelled, per trip
	FreightPerQuintal Paise `json:"freightPerQuintal"` // per quintal carried

	CommissionPct    Bps   `json:"commissionPct"`    // commission agent / arhatiya, % of the sale value
	MarketFeePct     Bps   `json:"marketFeePct"`     // market fee or cess, if deducted from the seller
	LabourPerQuintal Paise `json:"labourPerQuintal"` // hamali: unloading, cleaning, weighing, filling
	OtherPerQuintal  Paise `json:"otherPerQuintal"`  // any other per-quintal deduction
	OtherPerLot      Paise `json:"otherPerLot"`      // entry, toll, food — once per lot
	TransitLossPct   Bps   `json:"transitLossPct"`   // weight lost between farm and weighbridge

	Notes string `json:"notes,omitempty"`
}

// Validate refuses a market that would produce nonsense rather than letting it
// rank: a missing name, a negative charge, a distance to the moon.
func (m Market) Validate() error {
	if strings.TrimSpace(m.Name) == "" {
		return errors.New("a market needs a name that matches the price file")
	}
	if m.DistanceKm < 0 || m.DistanceKm > 5000 {
		return fmt.Errorf("%s: distance %d km is not between 0 and 5000", m.Name, m.DistanceKm)
	}
	for label, v := range map[string]Paise{
		"freight per trip": m.FreightPerTrip, "freight per km": m.FreightPerKm,
		"freight per quintal": m.FreightPerQuintal, "labour per quintal": m.LabourPerQuintal,
		"other per quintal": m.OtherPerQuintal, "other per lot": m.OtherPerLot,
	} {
		if v < 0 || v > MaxPaise {
			return fmt.Errorf("%s: %s must be between 0 and %s", m.Name, label, MaxPaise)
		}
	}
	if m.CommissionPct+m.MarketFeePct >= 100_00 {
		return fmt.Errorf("%s: commission and market fee together take the whole sale", m.Name)
	}
	if m.TransitLossPct >= 100_00 {
		return fmt.Errorf("%s: a transit loss of 100%% leaves nothing to sell", m.Name)
	}
	return nil
}

// Lot is what is being sold: how much, and in what size of vehicle.
type Lot struct {
	QuantityKg        int64 `json:"quantityKg"`
	VehicleCapacityKg int64 `json:"vehicleCapacityKg"` // 0 means it all goes in one trip
}

// MaxLotKg is 10,000 quintals — far past any one farmer's or FPO's lot, and
// the bound that keeps every product inside an int64.
const MaxLotKg = 1_000_000

// Validate refuses an empty lot or one past the bound.
func (l Lot) Validate() error {
	if l.QuantityKg <= 0 || l.QuantityKg > MaxLotKg {
		return fmt.Errorf("quantity must be between 1 and %d kg", MaxLotKg)
	}
	if l.VehicleCapacityKg < 0 || l.VehicleCapacityKg > MaxLotKg {
		return fmt.Errorf("vehicle capacity must be between 0 and %d kg", MaxLotKg)
	}
	return nil
}

// Trips is how many vehicle loads the lot takes.
func (l Lot) Trips() int64 {
	if l.VehicleCapacityKg <= 0 {
		return 1
	}
	return (l.QuantityKg + l.VehicleCapacityKg - 1) / l.VehicleCapacityKg
}

// Breakdown is the whole working from a reported price to money in hand.
type Breakdown struct {
	PricePerQuintal Paise `json:"pricePerQuintal"`
	QuantityKg      int64 `json:"quantityKg"`
	LostKg          int64 `json:"lostKg"`
	SoldKg          int64 `json:"soldKg"`
	Trips           int64 `json:"trips"`
	KmCharged       int64 `json:"kmCharged"`

	Gross      Paise `json:"gross"`
	Commission Paise `json:"commission"`
	MarketFee  Paise `json:"marketFee"`
	Labour     Paise `json:"labour"`
	Other      Paise `json:"other"`
	Freight    Paise `json:"freight"`
	Deductions Paise `json:"deductions"`
	Net        Paise `json:"net"`

	// NetPerQuintal is net divided by the quintals that left the farm — not the
	// quintals sold — because that is the figure to compare with selling at
	// the farm gate, where nothing is lost on the road.
	NetPerQuintal Paise `json:"netPerQuintal"`
}

// Realize works out what selling the lot at this market at this price leaves
// in the farmer's hand. Every step rounds to the nearest paisa:
//
//	sold        = quantity − quantity × transit loss
//	gross       = price per quintal × sold ÷ 100
//	commission  = gross × commission %
//	market fee  = gross × market fee %
//	labour      = labour per quintal × sold ÷ 100
//	other       = other per quintal × sold ÷ 100 + other per lot
//	freight     = trips × (per trip + per km × km) + per quintal × quantity ÷ 100
//	net         = gross − all of the above
func Realize(lot Lot, m Market, pricePerQuintal Paise) Breakdown {
	b := Breakdown{PricePerQuintal: pricePerQuintal, QuantityKg: lot.QuantityKg, Trips: lot.Trips()}
	b.LostKg = mulDiv(lot.QuantityKg, int64(m.TransitLossPct), 10_000)
	b.SoldKg = lot.QuantityKg - b.LostKg

	b.Gross = ofQuintals(pricePerQuintal, b.SoldKg)
	b.Commission = percentOf(b.Gross, m.CommissionPct)
	b.MarketFee = percentOf(b.Gross, m.MarketFeePct)
	b.Labour = ofQuintals(m.LabourPerQuintal, b.SoldKg)
	b.Other = ofQuintals(m.OtherPerQuintal, b.SoldKg) + m.OtherPerLot

	if m.FreightPerKm > 0 { // km only matter when something is charged on them
		b.KmCharged = m.DistanceKm
		if m.RoundTrip {
			b.KmCharged *= 2
		}
	}
	b.Freight = Paise(b.Trips)*(m.FreightPerTrip+m.FreightPerKm*Paise(b.KmCharged)) +
		ofQuintals(m.FreightPerQuintal, lot.QuantityKg)

	b.Deductions = b.Commission + b.MarketFee + b.Labour + b.Other + b.Freight
	b.Net = b.Gross - b.Deductions
	b.NetPerQuintal = Paise(mulDiv(int64(b.Net), 100, lot.QuantityKg))
	return b
}

// PriceToMatch is the lowest price per quintal at which this market would
// leave at least target in hand for this lot — "what would Azadpur have to pay
// to be worth the drive?". The rounding in Realize makes net a step function
// of price, so the estimate from the straight-line formula is corrected by
// stepping a paisa at a time to the exact boundary. ok is false when no price
// can reach the target (the charges take the whole sale).
func PriceToMatch(lot Lot, m Market, target Paise) (Paise, bool) {
	zero := Realize(lot, m, 0)
	keep := int64(10_000 - m.CommissionPct - m.MarketFeePct)
	if zero.SoldKg <= 0 || keep <= 0 {
		return 0, false
	}
	// net ≈ price × sold/100 × keep/10000 − fixed  ⇒  price ≈ (target + fixed) × 100 × 10000 / (sold × keep)
	fixed := -zero.Net
	guess := Paise(mulDiv(int64(target+fixed)*100, 10_000, zero.SoldKg*keep))
	if guess < 0 {
		guess = 0
	}
	for guess > 0 && Realize(lot, m, guess-1).Net >= target {
		guess--
	}
	for Realize(lot, m, guess).Net < target {
		guess++
		if guess > MaxPaise {
			return 0, false
		}
	}
	return guess, true
}

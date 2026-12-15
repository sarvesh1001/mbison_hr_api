package payroll

import "math"

type LedgerLine struct {
	Code   string  `json:"component_code"`
	Type   string  `json:"component_type"` // earning | deduction | employer_contribution
	Amount float64 `json:"amount"`
}

func ComputeStatutoryIndia(
	gross, basic float64,
	pfEnabled, esiEnabled, ptEnabled, tdsEnabled bool,
	monthlyTDSOverride float64,
) []LedgerLine {
	var out []LedgerLine
	if pfEnabled && basic > 0 {
		pfWage := math.Min(basic, 15000)
		empPF := math.Round(pfWage * 0.12)
		erPF := math.Round(pfWage * 0.12)
		if empPF > 0 {
			out = append(out, LedgerLine{Code: "PF_EMP", Type: "deduction", Amount: empPF})
		}
		if erPF > 0 {
			out = append(out, LedgerLine{Code: "PF_ER", Type: "employer_contribution", Amount: erPF})
		}
	}
	if esiEnabled && gross > 0 && gross <= 21000 {
		empESI := math.Ceil(gross * 0.0075)
		erESI := math.Ceil(gross * 0.0325)
		out = append(out, LedgerLine{Code: "ESI_EMP", Type: "deduction", Amount: empESI})
		out = append(out, LedgerLine{Code: "ESI_ER", Type: "employer_contribution", Amount: erESI})
	}
	if ptEnabled && gross > 10000 {
		out = append(out, LedgerLine{Code: "PT", Type: "deduction", Amount: 200})
	}
	if tdsEnabled && gross > 0 {
		tds := monthlyTDSOverride
		if tds <= 0 {
			tds = EstimateMonthlyTDSNewRegime(gross)
		}
		if tds > 0 {
			out = append(out, LedgerLine{Code: "TDS", Type: "deduction", Amount: math.Round(tds)})
		}
	}
	return out
}

// EstimateMonthlyTDSNewRegime estimates monthly TDS under India's New Tax
// Regime (FY 2025-26: Rs 75,000 standard deduction, Sec 87A rebate up to
// Rs 12,00,000 taxable income with marginal relief, plus 4% Health & Education Cess).
func EstimateMonthlyTDSNewRegime(monthlyGross float64) float64 {
	if monthlyGross <= 0 {
		return 0
	}
	annual := monthlyGross * 12.0
	taxable := math.Max(0, annual-75000.0)
	if taxable <= 1200000.0 {
		return 0
	}

	var tax float64
	slabs := []struct {
		limit float64
		rate  float64
	}{
		{400000, 0.00},
		{800000, 0.05},
		{1200000, 0.10},
		{1600000, 0.15},
		{2000000, 0.20},
		{2400000, 0.25},
	}
	prev := 0.0
	rem := taxable
	for _, s := range slabs {
		if taxable <= prev {
			break
		}
		band := math.Min(taxable, s.limit) - prev
		if band > 0 {
			tax += band * s.rate
		}
		prev = s.limit
		_ = rem
	}
	if taxable > 2400000 {
		tax += (taxable - 2400000) * 0.30
	}

	// Marginal relief just above Rs 12,00,000 taxable income
	excessOver12L := taxable - 1200000.0
	if tax > excessOver12L {
		tax = excessOver12L
	}

	// 4% Health & Education Cess
	annualTax := tax * 1.04
	return math.Round(annualTax / 12.0)
}
// Package shipping has the price of a parcel, by country and service.
package shipping

// ArgentinaStandard is the price in cents of a standard parcel to Argentina.
func ArgentinaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1100
	case grams <= 1000:
		return 1650
	case grams <= 2000:
		return 2450
	case grams <= 5000:
		return 3850
	case grams <= 10000:
		return 5250
	case grams <= 20000:
		return 6950
	}
	return 11100
}

// ArgentinaExpress is the price in cents of an express parcel to Argentina.
func ArgentinaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2050
	case grams <= 1000:
		return 3350
	case grams <= 2000:
		return 5000
	case grams <= 5000:
		return 6800
	case grams <= 10000:
		return 10900
	case grams <= 20000:
		return 17650
	}
	return 26850
}

// ArgentinaOvernight is the price in cents of an overnight parcel to Argentina.
func ArgentinaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3400
	case grams <= 1000:
		return 5750
	case grams <= 2000:
		return 7850
	case grams <= 5000:
		return 13100
	case grams <= 10000:
		return 22300
	case grams <= 20000:
		return 34450
	}
	return 53500
}

// ArgentinaFreight is the price in cents of a freight shipment to Argentina.
func ArgentinaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1550
	case grams <= 1000:
		return 2550
	case grams <= 2000:
		return 3650
	case grams <= 5000:
		return 5150
	case grams <= 10000:
		return 8450
	case grams <= 20000:
		return 10650
	}
	return 13850
}

// ArgentinaReturn is the price in cents of a returned parcel to Argentina.
func ArgentinaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 850
	case grams <= 1000:
		return 1450
	case grams <= 2000:
		return 1900
	case grams <= 5000:
		return 2600
	case grams <= 10000:
		return 3650
	case grams <= 20000:
		return 4700
	}
	return 7950
}

// AustraliaStandard is the price in cents of a standard parcel to Australia.
func AustraliaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 1800
	case grams <= 2000:
		return 2450
	case grams <= 5000:
		return 4100
	case grams <= 10000:
		return 6050
	case grams <= 20000:
		return 9750
	}
	return 12750
}

// AustraliaExpress is the price in cents of an express parcel to Australia.
func AustraliaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2250
	case grams <= 1000:
		return 3000
	case grams <= 2000:
		return 4350
	case grams <= 5000:
		return 6800
	case grams <= 10000:
		return 9800
	case grams <= 20000:
		return 15300
	}
	return 24150
}

// AustraliaOvernight is the price in cents of an overnight parcel to Australia.
func AustraliaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3700
	case grams <= 1000:
		return 4750
	case grams <= 2000:
		return 5950
	case grams <= 5000:
		return 9700
	case grams <= 10000:
		return 13450
	case grams <= 20000:
		return 16900
	}
	return 26150
}

// AustraliaFreight is the price in cents of a freight shipment to Australia.
func AustraliaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1650
	case grams <= 1000:
		return 2550
	case grams <= 2000:
		return 3750
	case grams <= 5000:
		return 6200
	case grams <= 10000:
		return 8800
	case grams <= 20000:
		return 14200
	}
	return 20350
}

// AustraliaReturn is the price in cents of a returned parcel to Australia.
func AustraliaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 950
	case grams <= 1000:
		return 1350
	case grams <= 2000:
		return 2000
	case grams <= 5000:
		return 3100
	case grams <= 10000:
		return 5000
	case grams <= 20000:
		return 6650
	}
	return 8850
}

// AustriaStandard is the price in cents of a standard parcel to Austria.
func AustriaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1850
	case grams <= 1000:
		return 2500
	case grams <= 2000:
		return 4150
	case grams <= 5000:
		return 5600
	case grams <= 10000:
		return 8550
	case grams <= 20000:
		return 11500
	}
	return 18250
}

// AustriaExpress is the price in cents of an express parcel to Austria.
func AustriaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 3500
	case grams <= 1000:
		return 4600
	case grams <= 2000:
		return 7650
	case grams <= 5000:
		return 12400
	case grams <= 10000:
		return 18050
	case grams <= 20000:
		return 24350
	}
	return 30550
}

// AustriaOvernight is the price in cents of an overnight parcel to Austria.
func AustriaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 5750
	case grams <= 1000:
		return 9550
	case grams <= 2000:
		return 15050
	case grams <= 5000:
		return 24950
	case grams <= 10000:
		return 38300
	case grams <= 20000:
		return 64250
	}
	return 107900
}

// AustriaFreight is the price in cents of a freight shipment to Austria.
func AustriaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2600
	case grams <= 1000:
		return 4100
	case grams <= 2000:
		return 7000
	case grams <= 5000:
		return 9300
	case grams <= 10000:
		return 12050
	case grams <= 20000:
		return 16100
	}
	return 23550
}

// AustriaReturn is the price in cents of a returned parcel to Austria.
func AustriaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1500
	case grams <= 1000:
		return 2450
	case grams <= 2000:
		return 3400
	case grams <= 5000:
		return 4700
	case grams <= 10000:
		return 6850
	case grams <= 20000:
		return 10900
	}
	return 15800
}

// BelgiumStandard is the price in cents of a standard parcel to Belgium.
func BelgiumStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1450
	case grams <= 1000:
		return 2450
	case grams <= 2000:
		return 4000
	case grams <= 5000:
		return 5550
	case grams <= 10000:
		return 7800
	case grams <= 20000:
		return 13050
	}
	return 16800
}

// BelgiumExpress is the price in cents of an express parcel to Belgium.
func BelgiumExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2750
	case grams <= 1000:
		return 3600
	case grams <= 2000:
		return 5150
	case grams <= 5000:
		return 7700
	case grams <= 10000:
		return 12350
	case grams <= 20000:
		return 15700
	}
	return 20950
}

// BelgiumOvernight is the price in cents of an overnight parcel to Belgium.
func BelgiumOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4500
	case grams <= 1000:
		return 7350
	case grams <= 2000:
		return 12050
	case grams <= 5000:
		return 17950
	case grams <= 10000:
		return 25400
	case grams <= 20000:
		return 35550
	}
	return 53700
}

// BelgiumFreight is the price in cents of a freight shipment to Belgium.
func BelgiumFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2050
	case grams <= 1000:
		return 2750
	case grams <= 2000:
		return 3800
	case grams <= 5000:
		return 5500
	case grams <= 10000:
		return 7900
	case grams <= 20000:
		return 10750
	}
	return 15350
}

// BelgiumReturn is the price in cents of a returned parcel to Belgium.
func BelgiumReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1150
	case grams <= 1000:
		return 1550
	case grams <= 2000:
		return 2200
	case grams <= 5000:
		return 3450
	case grams <= 10000:
		return 4500
	case grams <= 20000:
		return 5700
	}
	return 8500
}

// BrazilStandard is the price in cents of a standard parcel to Brazil.
func BrazilStandard(grams int) int {
	switch {
	case grams <= 500:
		return 750
	case grams <= 1000:
		return 1250
	case grams <= 2000:
		return 1600
	case grams <= 5000:
		return 2100
	case grams <= 10000:
		return 2700
	case grams <= 20000:
		return 4050
	}
	return 5100
}

// BrazilExpress is the price in cents of an express parcel to Brazil.
func BrazilExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1450
	case grams <= 1000:
		return 2100
	case grams <= 2000:
		return 2850
	case grams <= 5000:
		return 4650
	case grams <= 10000:
		return 6100
	case grams <= 20000:
		return 10250
	}
	return 13100
}

// BrazilOvernight is the price in cents of an overnight parcel to Brazil.
func BrazilOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 2350
	case grams <= 1000:
		return 2950
	case grams <= 2000:
		return 4400
	case grams <= 5000:
		return 6600
	case grams <= 10000:
		return 10800
	case grams <= 20000:
		return 14800
	}
	return 24100
}

// BrazilFreight is the price in cents of a freight shipment to Brazil.
func BrazilFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1050
	case grams <= 1000:
		return 1600
	case grams <= 2000:
		return 2600
	case grams <= 5000:
		return 4400
	case grams <= 10000:
		return 6750
	case grams <= 20000:
		return 8750
	}
	return 12500
}

// BrazilReturn is the price in cents of a returned parcel to Brazil.
func BrazilReturn(grams int) int {
	switch {
	case grams <= 500:
		return 600
	case grams <= 1000:
		return 850
	case grams <= 2000:
		return 1400
	case grams <= 5000:
		return 2050
	case grams <= 10000:
		return 3150
	case grams <= 20000:
		return 4700
	}
	return 7750
}

// BulgariaStandard is the price in cents of a standard parcel to Bulgaria.
func BulgariaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1650
	case grams <= 1000:
		return 2250
	case grams <= 2000:
		return 3300
	case grams <= 5000:
		return 4400
	case grams <= 10000:
		return 5850
	case grams <= 20000:
		return 8750
	}
	return 13350
}

// BulgariaExpress is the price in cents of an express parcel to Bulgaria.
func BulgariaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 3100
	case grams <= 1000:
		return 4250
	case grams <= 2000:
		return 7250
	case grams <= 5000:
		return 11200
	case grams <= 10000:
		return 17550
	case grams <= 20000:
		return 23700
	}
	return 30650
}

// BulgariaOvernight is the price in cents of an overnight parcel to Bulgaria.
func BulgariaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 5050
	case grams <= 1000:
		return 7800
	case grams <= 2000:
		return 11750
	case grams <= 5000:
		return 16850
	case grams <= 10000:
		return 22050
	case grams <= 20000:
		return 31500
	}
	return 46900
}

// BulgariaFreight is the price in cents of a freight shipment to Bulgaria.
func BulgariaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2300
	case grams <= 1000:
		return 3150
	case grams <= 2000:
		return 5050
	case grams <= 5000:
		return 6450
	case grams <= 10000:
		return 8450
	case grams <= 20000:
		return 13000
	}
	return 21100
}

// BulgariaReturn is the price in cents of a returned parcel to Bulgaria.
func BulgariaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1300
	case grams <= 1000:
		return 2100
	case grams <= 2000:
		return 3550
	case grams <= 5000:
		return 5100
	case grams <= 10000:
		return 7900
	case grams <= 20000:
		return 10950
	}
	return 17900
}

// CanadaStandard is the price in cents of a standard parcel to Canada.
func CanadaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1500
	case grams <= 1000:
		return 1900
	case grams <= 2000:
		return 2950
	case grams <= 5000:
		return 4250
	case grams <= 10000:
		return 5600
	case grams <= 20000:
		return 7600
	}
	return 9950
}

// CanadaExpress is the price in cents of an express parcel to Canada.
func CanadaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2850
	case grams <= 1000:
		return 4300
	case grams <= 2000:
		return 5700
	case grams <= 5000:
		return 8950
	case grams <= 10000:
		return 11850
	case grams <= 20000:
		return 16750
	}
	return 21400
}

// CanadaOvernight is the price in cents of an overnight parcel to Canada.
func CanadaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4700
	case grams <= 1000:
		return 6400
	case grams <= 2000:
		return 9650
	case grams <= 5000:
		return 15950
	case grams <= 10000:
		return 21800
	case grams <= 20000:
		return 34400
	}
	return 56150
}

// CanadaFreight is the price in cents of a freight shipment to Canada.
func CanadaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2100
	case grams <= 1000:
		return 3400
	case grams <= 2000:
		return 4750
	case grams <= 5000:
		return 6700
	case grams <= 10000:
		return 11200
	case grams <= 20000:
		return 17200
	}
	return 23650
}

// CanadaReturn is the price in cents of a returned parcel to Canada.
func CanadaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 2050
	case grams <= 2000:
		return 3000
	case grams <= 5000:
		return 5000
	case grams <= 10000:
		return 7950
	case grams <= 20000:
		return 13150
	}
	return 20500
}

// ChileStandard is the price in cents of a standard parcel to Chile.
func ChileStandard(grams int) int {
	switch {
	case grams <= 500:
		return 800
	case grams <= 1000:
		return 1150
	case grams <= 2000:
		return 1850
	case grams <= 5000:
		return 2800
	case grams <= 10000:
		return 3650
	case grams <= 20000:
		return 6000
	}
	return 7750
}

// ChileExpress is the price in cents of an express parcel to Chile.
func ChileExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1500
	case grams <= 1000:
		return 1900
	case grams <= 2000:
		return 2500
	case grams <= 5000:
		return 3600
	case grams <= 10000:
		return 5050
	case grams <= 20000:
		return 6700
	}
	return 9000
}

// ChileOvernight is the price in cents of an overnight parcel to Chile.
func ChileOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 2500
	case grams <= 1000:
		return 3200
	case grams <= 2000:
		return 4000
	case grams <= 5000:
		return 6050
	case grams <= 10000:
		return 9500
	case grams <= 20000:
		return 15500
	}
	return 22900
}

// ChileFreight is the price in cents of a freight shipment to Chile.
func ChileFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1100
	case grams <= 1000:
		return 1900
	case grams <= 2000:
		return 3150
	case grams <= 5000:
		return 4400
	case grams <= 10000:
		return 6150
	case grams <= 20000:
		return 10300
	}
	return 14650
}

// ChileReturn is the price in cents of a returned parcel to Chile.
func ChileReturn(grams int) int {
	switch {
	case grams <= 500:
		return 650
	case grams <= 1000:
		return 1050
	case grams <= 2000:
		return 1700
	case grams <= 5000:
		return 2750
	case grams <= 10000:
		return 4250
	case grams <= 20000:
		return 5800
	}
	return 8950
}

// ColombiaStandard is the price in cents of a standard parcel to Colombia.
func ColombiaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1300
	case grams <= 1000:
		return 1850
	case grams <= 2000:
		return 2550
	case grams <= 5000:
		return 4050
	case grams <= 10000:
		return 5200
	case grams <= 20000:
		return 7050
	}
	return 8900
}

// ColombiaExpress is the price in cents of an express parcel to Colombia.
func ColombiaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2450
	case grams <= 1000:
		return 3850
	case grams <= 2000:
		return 6250
	case grams <= 5000:
		return 9800
	case grams <= 10000:
		return 12800
	case grams <= 20000:
		return 19600
	}
	return 28650
}

// ColombiaOvernight is the price in cents of an overnight parcel to Colombia.
func ColombiaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4000
	case grams <= 1000:
		return 5450
	case grams <= 2000:
		return 8650
	case grams <= 5000:
		return 11700
	case grams <= 10000:
		return 17500
	case grams <= 20000:
		return 29450
	}
	return 36850
}

// ColombiaFreight is the price in cents of a freight shipment to Colombia.
func ColombiaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1800
	case grams <= 1000:
		return 3000
	case grams <= 2000:
		return 3850
	case grams <= 5000:
		return 5000
	case grams <= 10000:
		return 7750
	case grams <= 20000:
		return 12800
	}
	return 17300
}

// ColombiaReturn is the price in cents of a returned parcel to Colombia.
func ColombiaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1050
	case grams <= 1000:
		return 1650
	case grams <= 2000:
		return 2400
	case grams <= 5000:
		return 3950
	case grams <= 10000:
		return 5200
	case grams <= 20000:
		return 7750
	}
	return 11650
}

// CroatiaStandard is the price in cents of a standard parcel to Croatia.
func CroatiaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1000
	case grams <= 1000:
		return 1450
	case grams <= 2000:
		return 1850
	case grams <= 5000:
		return 2800
	case grams <= 10000:
		return 3700
	case grams <= 20000:
		return 6100
	}
	return 8400
}

// CroatiaExpress is the price in cents of an express parcel to Croatia.
func CroatiaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1850
	case grams <= 1000:
		return 2500
	case grams <= 2000:
		return 3700
	case grams <= 5000:
		return 5100
	case grams <= 10000:
		return 7150
	case grams <= 20000:
		return 11700
	}
	return 14800
}

// CroatiaOvernight is the price in cents of an overnight parcel to Croatia.
func CroatiaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3050
	case grams <= 1000:
		return 4300
	case grams <= 2000:
		return 5700
	case grams <= 5000:
		return 8400
	case grams <= 10000:
		return 10650
	case grams <= 20000:
		return 17450
	}
	return 27450
}

// CroatiaFreight is the price in cents of a freight shipment to Croatia.
func CroatiaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1350
	case grams <= 1000:
		return 2050
	case grams <= 2000:
		return 3350
	case grams <= 5000:
		return 5300
	case grams <= 10000:
		return 7400
	case grams <= 20000:
		return 11650
	}
	return 16050
}

// CroatiaReturn is the price in cents of a returned parcel to Croatia.
func CroatiaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 800
	case grams <= 1000:
		return 1250
	case grams <= 2000:
		return 1550
	case grams <= 5000:
		return 2400
	case grams <= 10000:
		return 3150
	case grams <= 20000:
		return 4450
	}
	return 7300
}

// CyprusStandard is the price in cents of a standard parcel to Cyprus.
func CyprusStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1700
	case grams <= 1000:
		return 2300
	case grams <= 2000:
		return 3650
	case grams <= 5000:
		return 4600
	case grams <= 10000:
		return 7600
	case grams <= 20000:
		return 11900
	}
	return 20200
}

// CyprusExpress is the price in cents of an express parcel to Cyprus.
func CyprusExpress(grams int) int {
	switch {
	case grams <= 500:
		return 3250
	case grams <= 1000:
		return 4200
	case grams <= 2000:
		return 6050
	case grams <= 5000:
		return 9650
	case grams <= 10000:
		return 12400
	case grams <= 20000:
		return 19950
	}
	return 30200
}

// CyprusOvernight is the price in cents of an overnight parcel to Cyprus.
func CyprusOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 5300
	case grams <= 1000:
		return 6850
	case grams <= 2000:
		return 9850
	case grams <= 5000:
		return 12550
	case grams <= 10000:
		return 16000
	case grams <= 20000:
		return 26700
	}
	return 39200
}

// CyprusFreight is the price in cents of a freight shipment to Cyprus.
func CyprusFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2400
	case grams <= 1000:
		return 3300
	case grams <= 2000:
		return 4600
	case grams <= 5000:
		return 5800
	case grams <= 10000:
		return 9150
	case grams <= 20000:
		return 15400
	}
	return 22150
}

// CyprusReturn is the price in cents of a returned parcel to Cyprus.
func CyprusReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1350
	case grams <= 1000:
		return 2150
	case grams <= 2000:
		return 3600
	case grams <= 5000:
		return 5450
	case grams <= 10000:
		return 7550
	case grams <= 20000:
		return 12250
	}
	return 18500
}

// DenmarkStandard is the price in cents of a standard parcel to Denmark.
func DenmarkStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1400
	case grams <= 1000:
		return 2050
	case grams <= 2000:
		return 3450
	case grams <= 5000:
		return 5750
	case grams <= 10000:
		return 9150
	case grams <= 20000:
		return 12500
	}
	return 15700
}

// DenmarkExpress is the price in cents of an express parcel to Denmark.
func DenmarkExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2600
	case grams <= 1000:
		return 3550
	case grams <= 2000:
		return 4750
	case grams <= 5000:
		return 6850
	case grams <= 10000:
		return 10800
	case grams <= 20000:
		return 17350
	}
	return 27650
}

// DenmarkOvernight is the price in cents of an overnight parcel to Denmark.
func DenmarkOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4300
	case grams <= 1000:
		return 5500
	case grams <= 2000:
		return 9000
	case grams <= 5000:
		return 14950
	case grams <= 10000:
		return 20350
	case grams <= 20000:
		return 33050
	}
	return 52550
}

// DenmarkFreight is the price in cents of a freight shipment to Denmark.
func DenmarkFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1950
	case grams <= 1000:
		return 2650
	case grams <= 2000:
		return 3850
	case grams <= 5000:
		return 5000
	case grams <= 10000:
		return 7150
	case grams <= 20000:
		return 12100
	}
	return 18350
}

// DenmarkReturn is the price in cents of a returned parcel to Denmark.
func DenmarkReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1100
	case grams <= 1000:
		return 1600
	case grams <= 2000:
		return 2400
	case grams <= 5000:
		return 3950
	case grams <= 10000:
		return 5350
	case grams <= 20000:
		return 9000
	}
	return 12800
}

// EcuadorStandard is the price in cents of a standard parcel to Ecuador.
func EcuadorStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1350
	case grams <= 1000:
		return 1900
	case grams <= 2000:
		return 2550
	case grams <= 5000:
		return 3750
	case grams <= 10000:
		return 5750
	case grams <= 20000:
		return 8750
	}
	return 11900
}

// EcuadorExpress is the price in cents of an express parcel to Ecuador.
func EcuadorExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2550
	case grams <= 1000:
		return 3400
	case grams <= 2000:
		return 5550
	case grams <= 5000:
		return 7200
	case grams <= 10000:
		return 12000
	case grams <= 20000:
		return 18600
	}
	return 30200
}

// EcuadorOvernight is the price in cents of an overnight parcel to Ecuador.
func EcuadorOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4200
	case grams <= 1000:
		return 6500
	case grams <= 2000:
		return 8800
	case grams <= 5000:
		return 12500
	case grams <= 10000:
		return 15650
	case grams <= 20000:
		return 21850
	}
	return 33100
}

// EcuadorFreight is the price in cents of a freight shipment to Ecuador.
func EcuadorFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1900
	case grams <= 1000:
		return 2450
	case grams <= 2000:
		return 4050
	case grams <= 5000:
		return 5750
	case grams <= 10000:
		return 9150
	case grams <= 20000:
		return 14250
	}
	return 19600
}

// EcuadorReturn is the price in cents of a returned parcel to Ecuador.
func EcuadorReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1100
	case grams <= 1000:
		return 1400
	case grams <= 2000:
		return 1800
	case grams <= 5000:
		return 2450
	case grams <= 10000:
		return 3200
	case grams <= 20000:
		return 5200
	}
	return 7150
}

// EgyptStandard is the price in cents of a standard parcel to Egypt.
func EgyptStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1800
	case grams <= 1000:
		return 2250
	case grams <= 2000:
		return 3250
	case grams <= 5000:
		return 5100
	case grams <= 10000:
		return 7200
	case grams <= 20000:
		return 10800
	}
	return 16500
}

// EgyptExpress is the price in cents of an express parcel to Egypt.
func EgyptExpress(grams int) int {
	switch {
	case grams <= 500:
		return 3400
	case grams <= 1000:
		return 4650
	case grams <= 2000:
		return 7400
	case grams <= 5000:
		return 11750
	case grams <= 10000:
		return 15050
	case grams <= 20000:
		return 23550
	}
	return 30100
}

// EgyptOvernight is the price in cents of an overnight parcel to Egypt.
func EgyptOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 5550
	case grams <= 1000:
		return 9300
	case grams <= 2000:
		return 12750
	case grams <= 5000:
		return 21100
	case grams <= 10000:
		return 33350
	case grams <= 20000:
		return 44650
	}
	return 74650
}

// EgyptFreight is the price in cents of a freight shipment to Egypt.
func EgyptFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2500
	case grams <= 1000:
		return 3750
	case grams <= 2000:
		return 4800
	case grams <= 5000:
		return 7600
	case grams <= 10000:
		return 10900
	case grams <= 20000:
		return 14150
	}
	return 21300
}

// EgyptReturn is the price in cents of a returned parcel to Egypt.
func EgyptReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1450
	case grams <= 1000:
		return 2150
	case grams <= 2000:
		return 3050
	case grams <= 5000:
		return 5100
	case grams <= 10000:
		return 7700
	case grams <= 20000:
		return 11400
	}
	return 16550
}

// EstoniaStandard is the price in cents of a standard parcel to Estonia.
func EstoniaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1450
	case grams <= 1000:
		return 2350
	case grams <= 2000:
		return 3500
	case grams <= 5000:
		return 4800
	case grams <= 10000:
		return 8150
	case grams <= 20000:
		return 11700
	}
	return 15000
}

// EstoniaExpress is the price in cents of an express parcel to Estonia.
func EstoniaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2750
	case grams <= 1000:
		return 3700
	case grams <= 2000:
		return 5850
	case grams <= 5000:
		return 9850
	case grams <= 10000:
		return 14600
	case grams <= 20000:
		return 20850
	}
	return 32950
}

// EstoniaOvernight is the price in cents of an overnight parcel to Estonia.
func EstoniaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4450
	case grams <= 1000:
		return 7450
	case grams <= 2000:
		return 12250
	case grams <= 5000:
		return 15400
	case grams <= 10000:
		return 25600
	case grams <= 20000:
		return 42000
	}
	return 57650
}

// EstoniaFreight is the price in cents of a freight shipment to Estonia.
func EstoniaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2000
	case grams <= 1000:
		return 2650
	case grams <= 2000:
		return 3900
	case grams <= 5000:
		return 5900
	case grams <= 10000:
		return 8600
	case grams <= 20000:
		return 12500
	}
	return 19700
}

// EstoniaReturn is the price in cents of a returned parcel to Estonia.
func EstoniaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1150
	case grams <= 1000:
		return 1900
	case grams <= 2000:
		return 3150
	case grams <= 5000:
		return 4200
	case grams <= 10000:
		return 5300
	case grams <= 20000:
		return 7450
	}
	return 10350
}

// FinlandStandard is the price in cents of a standard parcel to Finland.
func FinlandStandard(grams int) int {
	switch {
	case grams <= 500:
		return 750
	case grams <= 1000:
		return 1250
	case grams <= 2000:
		return 1950
	case grams <= 5000:
		return 3200
	case grams <= 10000:
		return 4250
	case grams <= 20000:
		return 7100
	}
	return 10550
}

// FinlandExpress is the price in cents of an express parcel to Finland.
func FinlandExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1400
	case grams <= 1000:
		return 2100
	case grams <= 2000:
		return 3250
	case grams <= 5000:
		return 5100
	case grams <= 10000:
		return 7000
	case grams <= 20000:
		return 10000
	}
	return 14150
}

// FinlandOvernight is the price in cents of an overnight parcel to Finland.
func FinlandOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 2250
	case grams <= 1000:
		return 3750
	case grams <= 2000:
		return 5050
	case grams <= 5000:
		return 8350
	case grams <= 10000:
		return 13700
	case grams <= 20000:
		return 21300
	}
	return 33000
}

// FinlandFreight is the price in cents of a freight shipment to Finland.
func FinlandFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1000
	case grams <= 1000:
		return 1700
	case grams <= 2000:
		return 2300
	case grams <= 5000:
		return 3100
	case grams <= 10000:
		return 4950
	case grams <= 20000:
		return 7050
	}
	return 9600
}

// FinlandReturn is the price in cents of a returned parcel to Finland.
func FinlandReturn(grams int) int {
	switch {
	case grams <= 500:
		return 600
	case grams <= 1000:
		return 950
	case grams <= 2000:
		return 1550
	case grams <= 5000:
		return 2550
	case grams <= 10000:
		return 4200
	case grams <= 20000:
		return 6100
	}
	return 8650
}

// FranceStandard is the price in cents of a standard parcel to France.
func FranceStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1500
	case grams <= 1000:
		return 2400
	case grams <= 2000:
		return 3950
	case grams <= 5000:
		return 5800
	case grams <= 10000:
		return 7450
	case grams <= 20000:
		return 11050
	}
	return 18000
}

// FranceExpress is the price in cents of an express parcel to France.
func FranceExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2800
	case grams <= 1000:
		return 4050
	case grams <= 2000:
		return 5950
	case grams <= 5000:
		return 8050
	case grams <= 10000:
		return 12100
	case grams <= 20000:
		return 17200
	}
	return 24600
}

// FranceOvernight is the price in cents of an overnight parcel to France.
func FranceOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4600
	case grams <= 1000:
		return 7200
	case grams <= 2000:
		return 9650
	case grams <= 5000:
		return 16000
	case grams <= 10000:
		return 26150
	case grams <= 20000:
		return 38200
	}
	return 62150
}

// FranceFreight is the price in cents of a freight shipment to France.
func FranceFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2050
	case grams <= 1000:
		return 2700
	case grams <= 2000:
		return 4550
	case grams <= 5000:
		return 6250
	case grams <= 10000:
		return 10150
	case grams <= 20000:
		return 13450
	}
	return 21850
}

// FranceReturn is the price in cents of a returned parcel to France.
func FranceReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 2000
	case grams <= 2000:
		return 2700
	case grams <= 5000:
		return 4100
	case grams <= 10000:
		return 6400
	case grams <= 20000:
		return 10700
	}
	return 14450
}

// GeorgiaStandard is the price in cents of a standard parcel to Georgia.
func GeorgiaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 2000
	case grams <= 2000:
		return 2550
	case grams <= 5000:
		return 3550
	case grams <= 10000:
		return 4900
	case grams <= 20000:
		return 7350
	}
	return 9500
}

// GeorgiaExpress is the price in cents of an express parcel to Georgia.
func GeorgiaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2300
	case grams <= 1000:
		return 3600
	case grams <= 2000:
		return 5100
	case grams <= 5000:
		return 8100
	case grams <= 10000:
		return 11350
	case grams <= 20000:
		return 16250
	}
	return 27500
}

// GeorgiaOvernight is the price in cents of an overnight parcel to Georgia.
func GeorgiaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3800
	case grams <= 1000:
		return 5050
	case grams <= 2000:
		return 6550
	case grams <= 5000:
		return 10250
	case grams <= 10000:
		return 16150
	case grams <= 20000:
		return 20750
	}
	return 31550
}

// GeorgiaFreight is the price in cents of a freight shipment to Georgia.
func GeorgiaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1700
	case grams <= 1000:
		return 2250
	case grams <= 2000:
		return 2850
	case grams <= 5000:
		return 4850
	case grams <= 10000:
		return 6100
	case grams <= 20000:
		return 8350
	}
	return 13750
}

// GeorgiaReturn is the price in cents of a returned parcel to Georgia.
func GeorgiaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1000
	case grams <= 1000:
		return 1650
	case grams <= 2000:
		return 2400
	case grams <= 5000:
		return 3150
	case grams <= 10000:
		return 3950
	case grams <= 20000:
		return 6150
	}
	return 8050
}

// GermanyStandard is the price in cents of a standard parcel to Germany.
func GermanyStandard(grams int) int {
	switch {
	case grams <= 500:
		return 950
	case grams <= 1000:
		return 1600
	case grams <= 2000:
		return 2500
	case grams <= 5000:
		return 4100
	case grams <= 10000:
		return 5600
	case grams <= 20000:
		return 9150
	}
	return 14850
}

// GermanyExpress is the price in cents of an express parcel to Germany.
func GermanyExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1800
	case grams <= 1000:
		return 2650
	case grams <= 2000:
		return 3800
	case grams <= 5000:
		return 5150
	case grams <= 10000:
		return 8300
	case grams <= 20000:
		return 13050
	}
	return 18700
}

// GermanyOvernight is the price in cents of an overnight parcel to Germany.
func GermanyOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 2950
	case grams <= 1000:
		return 4250
	case grams <= 2000:
		return 6000
	case grams <= 5000:
		return 8400
	case grams <= 10000:
		return 13100
	case grams <= 20000:
		return 17050
	}
	return 25550
}

// GermanyFreight is the price in cents of a freight shipment to Germany.
func GermanyFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1350
	case grams <= 1000:
		return 1900
	case grams <= 2000:
		return 2700
	case grams <= 5000:
		return 3750
	case grams <= 10000:
		return 5050
	case grams <= 20000:
		return 7600
	}
	return 9900
}

// GermanyReturn is the price in cents of a returned parcel to Germany.
func GermanyReturn(grams int) int {
	switch {
	case grams <= 500:
		return 750
	case grams <= 1000:
		return 1200
	case grams <= 2000:
		return 1650
	case grams <= 5000:
		return 2600
	case grams <= 10000:
		return 3900
	case grams <= 20000:
		return 6200
	}
	return 9450
}

// GreeceStandard is the price in cents of a standard parcel to Greece.
func GreeceStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 1700
	case grams <= 2000:
		return 2150
	case grams <= 5000:
		return 3250
	case grams <= 10000:
		return 4650
	case grams <= 20000:
		return 7600
	}
	return 9650
}

// GreeceExpress is the price in cents of an express parcel to Greece.
func GreeceExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2300
	case grams <= 1000:
		return 2900
	case grams <= 2000:
		return 3750
	case grams <= 5000:
		return 4800
	case grams <= 10000:
		return 7500
	case grams <= 20000:
		return 9850
	}
	return 12550
}

// GreeceOvernight is the price in cents of an overnight parcel to Greece.
func GreeceOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3700
	case grams <= 1000:
		return 4800
	case grams <= 2000:
		return 6450
	case grams <= 5000:
		return 8600
	case grams <= 10000:
		return 11550
	case grams <= 20000:
		return 18350
	}
	return 25300
}

// GreeceFreight is the price in cents of a freight shipment to Greece.
func GreeceFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1700
	case grams <= 1000:
		return 2400
	case grams <= 2000:
		return 3100
	case grams <= 5000:
		return 4450
	case grams <= 10000:
		return 6950
	case grams <= 20000:
		return 8750
	}
	return 11250
}

// GreeceReturn is the price in cents of a returned parcel to Greece.
func GreeceReturn(grams int) int {
	switch {
	case grams <= 500:
		return 950
	case grams <= 1000:
		return 1450
	case grams <= 2000:
		return 2200
	case grams <= 5000:
		return 3200
	case grams <= 10000:
		return 5400
	case grams <= 20000:
		return 8150
	}
	return 13350
}

// HungaryStandard is the price in cents of a standard parcel to Hungary.
func HungaryStandard(grams int) int {
	switch {
	case grams <= 500:
		return 900
	case grams <= 1000:
		return 1250
	case grams <= 2000:
		return 1950
	case grams <= 5000:
		return 3050
	case grams <= 10000:
		return 4850
	case grams <= 20000:
		return 7400
	}
	return 11650
}

// HungaryExpress is the price in cents of an express parcel to Hungary.
func HungaryExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1650
	case grams <= 1000:
		return 2250
	case grams <= 2000:
		return 3400
	case grams <= 5000:
		return 5000
	case grams <= 10000:
		return 8400
	case grams <= 20000:
		return 12250
	}
	return 17650
}

// HungaryOvernight is the price in cents of an overnight parcel to Hungary.
func HungaryOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 2750
	case grams <= 1000:
		return 3800
	case grams <= 2000:
		return 5350
	case grams <= 5000:
		return 6950
	case grams <= 10000:
		return 9550
	case grams <= 20000:
		return 12150
	}
	return 16150
}

// HungaryFreight is the price in cents of a freight shipment to Hungary.
func HungaryFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1250
	case grams <= 1000:
		return 1950
	case grams <= 2000:
		return 2950
	case grams <= 5000:
		return 4150
	case grams <= 10000:
		return 5600
	case grams <= 20000:
		return 8200
	}
	return 13100
}

// HungaryReturn is the price in cents of a returned parcel to Hungary.
func HungaryReturn(grams int) int {
	switch {
	case grams <= 500:
		return 700
	case grams <= 1000:
		return 1050
	case grams <= 2000:
		return 1700
	case grams <= 5000:
		return 2150
	case grams <= 10000:
		return 3450
	case grams <= 20000:
		return 5500
	}
	return 7000
}

// IcelandStandard is the price in cents of a standard parcel to Iceland.
func IcelandStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 2000
	case grams <= 2000:
		return 2500
	case grams <= 5000:
		return 3550
	case grams <= 10000:
		return 5000
	case grams <= 20000:
		return 7900
	}
	return 11050
}

// IcelandExpress is the price in cents of an express parcel to Iceland.
func IcelandExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2300
	case grams <= 1000:
		return 3400
	case grams <= 2000:
		return 4300
	case grams <= 5000:
		return 6100
	case grams <= 10000:
		return 10250
	case grams <= 20000:
		return 16850
	}
	return 23050
}

// IcelandOvernight is the price in cents of an overnight parcel to Iceland.
func IcelandOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3700
	case grams <= 1000:
		return 6050
	case grams <= 2000:
		return 9100
	case grams <= 5000:
		return 12100
	case grams <= 10000:
		return 16300
	case grams <= 20000:
		return 25350
	}
	return 36800
}

// IcelandFreight is the price in cents of a freight shipment to Iceland.
func IcelandFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1700
	case grams <= 1000:
		return 2600
	case grams <= 2000:
		return 4300
	case grams <= 5000:
		return 6750
	case grams <= 10000:
		return 9950
	case grams <= 20000:
		return 15650
	}
	return 23600
}

// IcelandReturn is the price in cents of a returned parcel to Iceland.
func IcelandReturn(grams int) int {
	switch {
	case grams <= 500:
		return 950
	case grams <= 1000:
		return 1500
	case grams <= 2000:
		return 1850
	case grams <= 5000:
		return 3150
	case grams <= 10000:
		return 4100
	case grams <= 20000:
		return 7000
	}
	return 10800
}

// IndiaStandard is the price in cents of a standard parcel to India.
func IndiaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1500
	case grams <= 1000:
		return 1950
	case grams <= 2000:
		return 3300
	case grams <= 5000:
		return 5050
	case grams <= 10000:
		return 7900
	case grams <= 20000:
		return 12950
	}
	return 18950
}

// IndiaExpress is the price in cents of an express parcel to India.
func IndiaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2900
	case grams <= 1000:
		return 3700
	case grams <= 2000:
		return 5400
	case grams <= 5000:
		return 7850
	case grams <= 10000:
		return 12250
	case grams <= 20000:
		return 18450
	}
	return 26600
}

// IndiaOvernight is the price in cents of an overnight parcel to India.
func IndiaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4700
	case grams <= 1000:
		return 7350
	case grams <= 2000:
		return 11300
	case grams <= 5000:
		return 14150
	case grams <= 10000:
		return 21800
	case grams <= 20000:
		return 36850
	}
	return 47900
}

// IndiaFreight is the price in cents of a freight shipment to India.
func IndiaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2150
	case grams <= 1000:
		return 2750
	case grams <= 2000:
		return 4400
	case grams <= 5000:
		return 6300
	case grams <= 10000:
		return 10050
	case grams <= 20000:
		return 14600
	}
	return 20400
}

// IndiaReturn is the price in cents of a returned parcel to India.
func IndiaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 1900
	case grams <= 2000:
		return 2900
	case grams <= 5000:
		return 4550
	case grams <= 10000:
		return 7100
	case grams <= 20000:
		return 11650
	}
	return 18450
}

// IndonesiaStandard is the price in cents of a standard parcel to Indonesia.
func IndonesiaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 750
	case grams <= 1000:
		return 1150
	case grams <= 2000:
		return 1700
	case grams <= 5000:
		return 2600
	case grams <= 10000:
		return 3850
	case grams <= 20000:
		return 6400
	}
	return 8450
}

// IndonesiaExpress is the price in cents of an express parcel to Indonesia.
func IndonesiaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1400
	case grams <= 1000:
		return 2250
	case grams <= 2000:
		return 3700
	case grams <= 5000:
		return 5400
	case grams <= 10000:
		return 6950
	case grams <= 20000:
		return 10950
	}
	return 16450
}

// IndonesiaOvernight is the price in cents of an overnight parcel to Indonesia.
func IndonesiaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 2300
	case grams <= 1000:
		return 3600
	case grams <= 2000:
		return 5600
	case grams <= 5000:
		return 8350
	case grams <= 10000:
		return 13700
	case grams <= 20000:
		return 18550
	}
	return 23450
}

// IndonesiaFreight is the price in cents of a freight shipment to Indonesia.
func IndonesiaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1050
	case grams <= 1000:
		return 1650
	case grams <= 2000:
		return 2600
	case grams <= 5000:
		return 3400
	case grams <= 10000:
		return 4600
	case grams <= 20000:
		return 5900
	}
	return 8250
}

// IndonesiaReturn is the price in cents of a returned parcel to Indonesia.
func IndonesiaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 600
	case grams <= 1000:
		return 900
	case grams <= 2000:
		return 1300
	case grams <= 5000:
		return 1750
	case grams <= 10000:
		return 2250
	case grams <= 20000:
		return 2850
	}
	return 4750
}

// IrelandStandard is the price in cents of a standard parcel to Ireland.
func IrelandStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1050
	case grams <= 1000:
		return 1550
	case grams <= 2000:
		return 2600
	case grams <= 5000:
		return 3500
	case grams <= 10000:
		return 5450
	case grams <= 20000:
		return 8950
	}
	return 11500
}

// IrelandExpress is the price in cents of an express parcel to Ireland.
func IrelandExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1950
	case grams <= 1000:
		return 3150
	case grams <= 2000:
		return 5250
	case grams <= 5000:
		return 6600
	case grams <= 10000:
		return 8450
	case grams <= 20000:
		return 11550
	}
	return 17050
}

// IrelandOvernight is the price in cents of an overnight parcel to Ireland.
func IrelandOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3200
	case grams <= 1000:
		return 4000
	case grams <= 2000:
		return 6100
	case grams <= 5000:
		return 9700
	case grams <= 10000:
		return 14650
	case grams <= 20000:
		return 22700
	}
	return 34750
}

// IrelandFreight is the price in cents of a freight shipment to Ireland.
func IrelandFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1450
	case grams <= 1000:
		return 2300
	case grams <= 2000:
		return 2950
	case grams <= 5000:
		return 4900
	case grams <= 10000:
		return 6400
	case grams <= 20000:
		return 8800
	}
	return 14400
}

// IrelandReturn is the price in cents of a returned parcel to Ireland.
func IrelandReturn(grams int) int {
	switch {
	case grams <= 500:
		return 800
	case grams <= 1000:
		return 1350
	case grams <= 2000:
		return 2300
	case grams <= 5000:
		return 3250
	case grams <= 10000:
		return 4450
	case grams <= 20000:
		return 7250
	}
	return 9800
}

// IsraelStandard is the price in cents of a standard parcel to Israel.
func IsraelStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 2000
	case grams <= 2000:
		return 2900
	case grams <= 5000:
		return 4250
	case grams <= 10000:
		return 6300
	case grams <= 20000:
		return 9300
	}
	return 12850
}

// IsraelExpress is the price in cents of an express parcel to Israel.
func IsraelExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2250
	case grams <= 1000:
		return 3800
	case grams <= 2000:
		return 5750
	case grams <= 5000:
		return 8900
	case grams <= 10000:
		return 13200
	case grams <= 20000:
		return 20150
	}
	return 33100
}

// IsraelOvernight is the price in cents of an overnight parcel to Israel.
func IsraelOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3650
	case grams <= 1000:
		return 5850
	case grams <= 2000:
		return 8700
	case grams <= 5000:
		return 11400
	case grams <= 10000:
		return 14500
	case grams <= 20000:
		return 20000
	}
	return 28100
}

// IsraelFreight is the price in cents of a freight shipment to Israel.
func IsraelFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1650
	case grams <= 1000:
		return 2500
	case grams <= 2000:
		return 3550
	case grams <= 5000:
		return 5100
	case grams <= 10000:
		return 8050
	case grams <= 20000:
		return 10350
	}
	return 15750
}

// IsraelReturn is the price in cents of a returned parcel to Israel.
func IsraelReturn(grams int) int {
	switch {
	case grams <= 500:
		return 950
	case grams <= 1000:
		return 1550
	case grams <= 2000:
		return 2650
	case grams <= 5000:
		return 3750
	case grams <= 10000:
		return 6100
	case grams <= 20000:
		return 8800
	}
	return 12700
}

// ItalyStandard is the price in cents of a standard parcel to Italy.
func ItalyStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1300
	case grams <= 1000:
		return 1950
	case grams <= 2000:
		return 2900
	case grams <= 5000:
		return 4150
	case grams <= 10000:
		return 5250
	case grams <= 20000:
		return 7450
	}
	return 9400
}

// ItalyExpress is the price in cents of an express parcel to Italy.
func ItalyExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2450
	case grams <= 1000:
		return 4100
	case grams <= 2000:
		return 5650
	case grams <= 5000:
		return 8050
	case grams <= 10000:
		return 12100
	case grams <= 20000:
		return 17800
	}
	return 22250
}

// ItalyOvernight is the price in cents of an overnight parcel to Italy.
func ItalyOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3950
	case grams <= 1000:
		return 5500
	case grams <= 2000:
		return 8500
	case grams <= 5000:
		return 12300
	case grams <= 10000:
		return 16900
	case grams <= 20000:
		return 27750
	}
	return 43750
}

// ItalyFreight is the price in cents of a freight shipment to Italy.
func ItalyFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1800
	case grams <= 1000:
		return 2950
	case grams <= 2000:
		return 4350
	case grams <= 5000:
		return 6950
	case grams <= 10000:
		return 10300
	case grams <= 20000:
		return 13850
	}
	return 19250
}

// ItalyReturn is the price in cents of a returned parcel to Italy.
func ItalyReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1000
	case grams <= 1000:
		return 1550
	case grams <= 2000:
		return 2100
	case grams <= 5000:
		return 3450
	case grams <= 10000:
		return 5550
	case grams <= 20000:
		return 8200
	}
	return 10650
}

// JapanStandard is the price in cents of a standard parcel to Japan.
func JapanStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1500
	case grams <= 1000:
		return 2000
	case grams <= 2000:
		return 3100
	case grams <= 5000:
		return 4650
	case grams <= 10000:
		return 7350
	case grams <= 20000:
		return 9900
	}
	return 14600
}

// JapanExpress is the price in cents of an express parcel to Japan.
func JapanExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2850
	case grams <= 1000:
		return 3750
	case grams <= 2000:
		return 4750
	case grams <= 5000:
		return 6200
	case grams <= 10000:
		return 8650
	case grams <= 20000:
		return 14400
	}
	return 19900
}

// JapanOvernight is the price in cents of an overnight parcel to Japan.
func JapanOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4600
	case grams <= 1000:
		return 6600
	case grams <= 2000:
		return 11100
	case grams <= 5000:
		return 16550
	case grams <= 10000:
		return 23050
	case grams <= 20000:
		return 35000
	}
	return 56550
}

// JapanFreight is the price in cents of a freight shipment to Japan.
func JapanFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2100
	case grams <= 1000:
		return 3100
	case grams <= 2000:
		return 4000
	case grams <= 5000:
		return 6100
	case grams <= 10000:
		return 9200
	case grams <= 20000:
		return 15400
	}
	return 25750
}

// JapanReturn is the price in cents of a returned parcel to Japan.
func JapanReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 1800
	case grams <= 2000:
		return 3050
	case grams <= 5000:
		return 3850
	case grams <= 10000:
		return 6400
	case grams <= 20000:
		return 10100
	}
	return 15800
}

// JordanStandard is the price in cents of a standard parcel to Jordan.
func JordanStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1400
	case grams <= 1000:
		return 1900
	case grams <= 2000:
		return 3050
	case grams <= 5000:
		return 4350
	case grams <= 10000:
		return 6150
	case grams <= 20000:
		return 8850
	}
	return 11900
}

// JordanExpress is the price in cents of an express parcel to Jordan.
func JordanExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2700
	case grams <= 1000:
		return 3450
	case grams <= 2000:
		return 4950
	case grams <= 5000:
		return 7650
	case grams <= 10000:
		return 9950
	case grams <= 20000:
		return 13650
	}
	return 22300
}

// JordanOvernight is the price in cents of an overnight parcel to Jordan.
func JordanOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4400
	case grams <= 1000:
		return 6050
	case grams <= 2000:
		return 8950
	case grams <= 5000:
		return 13400
	case grams <= 10000:
		return 21450
	case grams <= 20000:
		return 27700
	}
	return 35400
}

// JordanFreight is the price in cents of a freight shipment to Jordan.
func JordanFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2000
	case grams <= 1000:
		return 3350
	case grams <= 2000:
		return 4750
	case grams <= 5000:
		return 6200
	case grams <= 10000:
		return 9050
	case grams <= 20000:
		return 14800
	}
	return 20150
}

// JordanReturn is the price in cents of a returned parcel to Jordan.
func JordanReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1150
	case grams <= 1000:
		return 1650
	case grams <= 2000:
		return 2550
	case grams <= 5000:
		return 4150
	case grams <= 10000:
		return 6400
	case grams <= 20000:
		return 8700
	}
	return 11400
}

// KenyaStandard is the price in cents of a standard parcel to Kenya.
func KenyaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 900
	case grams <= 1000:
		return 1100
	case grams <= 2000:
		return 1650
	case grams <= 5000:
		return 2400
	case grams <= 10000:
		return 3450
	case grams <= 20000:
		return 4750
	}
	return 6600
}

// KenyaExpress is the price in cents of an express parcel to Kenya.
func KenyaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1650
	case grams <= 1000:
		return 2100
	case grams <= 2000:
		return 3450
	case grams <= 5000:
		return 5300
	case grams <= 10000:
		return 7700
	case grams <= 20000:
		return 11500
	}
	return 16550
}

// KenyaOvernight is the price in cents of an overnight parcel to Kenya.
func KenyaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 2750
	case grams <= 1000:
		return 3450
	case grams <= 2000:
		return 4750
	case grams <= 5000:
		return 6800
	case grams <= 10000:
		return 10750
	case grams <= 20000:
		return 15150
	}
	return 21200
}

// KenyaFreight is the price in cents of a freight shipment to Kenya.
func KenyaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1250
	case grams <= 1000:
		return 1700
	case grams <= 2000:
		return 2150
	case grams <= 5000:
		return 3050
	case grams <= 10000:
		return 4800
	case grams <= 20000:
		return 7550
	}
	return 9900
}

// KenyaReturn is the price in cents of a returned parcel to Kenya.
func KenyaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 700
	case grams <= 1000:
		return 1000
	case grams <= 2000:
		return 1400
	case grams <= 5000:
		return 1750
	case grams <= 10000:
		return 2600
	case grams <= 20000:
		return 3300
	}
	return 4150
}

// LatviaStandard is the price in cents of a standard parcel to Latvia.
func LatviaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1450
	case grams <= 1000:
		return 2000
	case grams <= 2000:
		return 3300
	case grams <= 5000:
		return 4250
	case grams <= 10000:
		return 7200
	case grams <= 20000:
		return 9000
	}
	return 12500
}

// LatviaExpress is the price in cents of an express parcel to Latvia.
func LatviaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2750
	case grams <= 1000:
		return 4350
	case grams <= 2000:
		return 6500
	case grams <= 5000:
		return 9800
	case grams <= 10000:
		return 16450
	case grams <= 20000:
		return 23750
	}
	return 31700
}

// LatviaOvernight is the price in cents of an overnight parcel to Latvia.
func LatviaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4450
	case grams <= 1000:
		return 6700
	case grams <= 2000:
		return 8750
	case grams <= 5000:
		return 11550
	case grams <= 10000:
		return 19350
	case grams <= 20000:
		return 32050
	}
	return 43500
}

// LatviaFreight is the price in cents of a freight shipment to Latvia.
func LatviaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2000
	case grams <= 1000:
		return 3100
	case grams <= 2000:
		return 3900
	case grams <= 5000:
		return 5700
	case grams <= 10000:
		return 8400
	case grams <= 20000:
		return 12900
	}
	return 17150
}

// LatviaReturn is the price in cents of a returned parcel to Latvia.
func LatviaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1150
	case grams <= 1000:
		return 1850
	case grams <= 2000:
		return 2600
	case grams <= 5000:
		return 4150
	case grams <= 10000:
		return 5650
	case grams <= 20000:
		return 8550
	}
	return 11400
}

// LithuaniaStandard is the price in cents of a standard parcel to Lithuania.
func LithuaniaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1000
	case grams <= 1000:
		return 1400
	case grams <= 2000:
		return 2050
	case grams <= 5000:
		return 3300
	case grams <= 10000:
		return 4950
	case grams <= 20000:
		return 7050
	}
	return 10000
}

// LithuaniaExpress is the price in cents of an express parcel to Lithuania.
func LithuaniaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1950
	case grams <= 1000:
		return 2850
	case grams <= 2000:
		return 4300
	case grams <= 5000:
		return 6000
	case grams <= 10000:
		return 8600
	case grams <= 20000:
		return 11900
	}
	return 16550
}

// LithuaniaOvernight is the price in cents of an overnight parcel to Lithuania.
func LithuaniaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3150
	case grams <= 1000:
		return 5250
	case grams <= 2000:
		return 8700
	case grams <= 5000:
		return 11400
	case grams <= 10000:
		return 18600
	case grams <= 20000:
		return 28550
	}
	return 37800
}

// LithuaniaFreight is the price in cents of a freight shipment to Lithuania.
func LithuaniaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1450
	case grams <= 1000:
		return 1950
	case grams <= 2000:
		return 2600
	case grams <= 5000:
		return 3450
	case grams <= 10000:
		return 5200
	case grams <= 20000:
		return 7000
	}
	return 10200
}

// LithuaniaReturn is the price in cents of a returned parcel to Lithuania.
func LithuaniaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 800
	case grams <= 1000:
		return 1100
	case grams <= 2000:
		return 1750
	case grams <= 5000:
		return 2300
	case grams <= 10000:
		return 3900
	case grams <= 20000:
		return 6500
	}
	return 10650
}

// LuxembourgStandard is the price in cents of a standard parcel to Luxembourg.
func LuxembourgStandard(grams int) int {
	switch {
	case grams <= 500:
		return 650
	case grams <= 1000:
		return 900
	case grams <= 2000:
		return 1500
	case grams <= 5000:
		return 2250
	case grams <= 10000:
		return 3400
	case grams <= 20000:
		return 4900
	}
	return 7250
}

// LuxembourgExpress is the price in cents of an express parcel to Luxembourg.
func LuxembourgExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 1900
	case grams <= 2000:
		return 2500
	case grams <= 5000:
		return 3300
	case grams <= 10000:
		return 4450
	case grams <= 20000:
		return 6800
	}
	return 10200
}

// LuxembourgOvernight is the price in cents of an overnight parcel to Luxembourg.
func LuxembourgOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 2000
	case grams <= 1000:
		return 3100
	case grams <= 2000:
		return 4600
	case grams <= 5000:
		return 7750
	case grams <= 10000:
		return 10650
	case grams <= 20000:
		return 17850
	}
	return 24250
}

// LuxembourgFreight is the price in cents of a freight shipment to Luxembourg.
func LuxembourgFreight(grams int) int {
	switch {
	case grams <= 500:
		return 900
	case grams <= 1000:
		return 1300
	case grams <= 2000:
		return 1650
	case grams <= 5000:
		return 2650
	case grams <= 10000:
		return 4100
	case grams <= 20000:
		return 5500
	}
	return 9350
}

// LuxembourgReturn is the price in cents of a returned parcel to Luxembourg.
func LuxembourgReturn(grams int) int {
	switch {
	case grams <= 500:
		return 500
	case grams <= 1000:
		return 850
	case grams <= 2000:
		return 1350
	case grams <= 5000:
		return 1800
	case grams <= 10000:
		return 2400
	case grams <= 20000:
		return 3500
	}
	return 4700
}

// MalaysiaStandard is the price in cents of a standard parcel to Malaysia.
func MalaysiaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 1800
	case grams <= 2000:
		return 2900
	case grams <= 5000:
		return 4150
	case grams <= 10000:
		return 6300
	case grams <= 20000:
		return 10600
	}
	return 16500
}

// MalaysiaExpress is the price in cents of an express parcel to Malaysia.
func MalaysiaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2300
	case grams <= 1000:
		return 3300
	case grams <= 2000:
		return 5200
	case grams <= 5000:
		return 7650
	case grams <= 10000:
		return 12400
	case grams <= 20000:
		return 15700
	}
	return 23100
}

// MalaysiaOvernight is the price in cents of an overnight parcel to Malaysia.
func MalaysiaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3800
	case grams <= 1000:
		return 6350
	case grams <= 2000:
		return 10150
	case grams <= 5000:
		return 15650
	case grams <= 10000:
		return 25200
	case grams <= 20000:
		return 41300
	}
	return 60900
}

// MalaysiaFreight is the price in cents of a freight shipment to Malaysia.
func MalaysiaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1700
	case grams <= 1000:
		return 2700
	case grams <= 2000:
		return 4350
	case grams <= 5000:
		return 5600
	case grams <= 10000:
		return 8050
	case grams <= 20000:
		return 10900
	}
	return 15700
}

// MalaysiaReturn is the price in cents of a returned parcel to Malaysia.
func MalaysiaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1000
	case grams <= 1000:
		return 1400
	case grams <= 2000:
		return 2200
	case grams <= 5000:
		return 3400
	case grams <= 10000:
		return 4900
	case grams <= 20000:
		return 6900
	}
	return 10200
}

// MaltaStandard is the price in cents of a standard parcel to Malta.
func MaltaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1700
	case grams <= 1000:
		return 2600
	case grams <= 2000:
		return 3700
	case grams <= 5000:
		return 6100
	case grams <= 10000:
		return 9450
	case grams <= 20000:
		return 14950
	}
	return 23450
}

// MaltaExpress is the price in cents of an express parcel to Malta.
func MaltaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 3200
	case grams <= 1000:
		return 4800
	case grams <= 2000:
		return 6650
	case grams <= 5000:
		return 8500
	case grams <= 10000:
		return 11700
	case grams <= 20000:
		return 14850
	}
	return 20750
}

// MaltaOvernight is the price in cents of an overnight parcel to Malta.
func MaltaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 5200
	case grams <= 1000:
		return 6800
	case grams <= 2000:
		return 11500
	case grams <= 5000:
		return 18450
	case grams <= 10000:
		return 27400
	case grams <= 20000:
		return 46300
	}
	return 65800
}

// MaltaFreight is the price in cents of a freight shipment to Malta.
func MaltaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2350
	case grams <= 1000:
		return 3800
	case grams <= 2000:
		return 5900
	case grams <= 5000:
		return 9950
	case grams <= 10000:
		return 12950
	case grams <= 20000:
		return 21350
	}
	return 33200
}

// MaltaReturn is the price in cents of a returned parcel to Malta.
func MaltaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1350
	case grams <= 1000:
		return 1750
	case grams <= 2000:
		return 2850
	case grams <= 5000:
		return 4000
	case grams <= 10000:
		return 6650
	case grams <= 20000:
		return 9250
	}
	return 11900
}

// MexicoStandard is the price in cents of a standard parcel to Mexico.
func MexicoStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1350
	case grams <= 1000:
		return 1850
	case grams <= 2000:
		return 2500
	case grams <= 5000:
		return 4050
	case grams <= 10000:
		return 6100
	case grams <= 20000:
		return 8500
	}
	return 13900
}

// MexicoExpress is the price in cents of an express parcel to Mexico.
func MexicoExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2550
	case grams <= 1000:
		return 3900
	case grams <= 2000:
		return 5350
	case grams <= 5000:
		return 8750
	case grams <= 10000:
		return 11600
	case grams <= 20000:
		return 18650
	}
	return 24300
}

// MexicoOvernight is the price in cents of an overnight parcel to Mexico.
func MexicoOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4100
	case grams <= 1000:
		return 6550
	case grams <= 2000:
		return 9650
	case grams <= 5000:
		return 15350
	case grams <= 10000:
		return 19250
	case grams <= 20000:
		return 32100
	}
	return 40750
}

// MexicoFreight is the price in cents of a freight shipment to Mexico.
func MexicoFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1850
	case grams <= 1000:
		return 2950
	case grams <= 2000:
		return 4850
	case grams <= 5000:
		return 7500
	case grams <= 10000:
		return 10350
	case grams <= 20000:
		return 14900
	}
	return 19900
}

// MexicoReturn is the price in cents of a returned parcel to Mexico.
func MexicoReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1050
	case grams <= 1000:
		return 1500
	case grams <= 2000:
		return 2300
	case grams <= 5000:
		return 3250
	case grams <= 10000:
		return 4800
	case grams <= 20000:
		return 8000
	}
	return 13450
}

// MoroccoStandard is the price in cents of a standard parcel to Morocco.
func MoroccoStandard(grams int) int {
	switch {
	case grams <= 500:
		return 600
	case grams <= 1000:
		return 800
	case grams <= 2000:
		return 1050
	case grams <= 5000:
		return 1450
	case grams <= 10000:
		return 1850
	case grams <= 20000:
		return 2600
	}
	return 3550
}

// MoroccoExpress is the price in cents of an express parcel to Morocco.
func MoroccoExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1150
	case grams <= 1000:
		return 1750
	case grams <= 2000:
		return 2500
	case grams <= 5000:
		return 4000
	case grams <= 10000:
		return 5150
	case grams <= 20000:
		return 7200
	}
	return 9650
}

// MoroccoOvernight is the price in cents of an overnight parcel to Morocco.
func MoroccoOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 1900
	case grams <= 1000:
		return 2500
	case grams <= 2000:
		return 3650
	case grams <= 5000:
		return 5750
	case grams <= 10000:
		return 7900
	case grams <= 20000:
		return 11250
	}
	return 18950
}

// MoroccoFreight is the price in cents of a freight shipment to Morocco.
func MoroccoFreight(grams int) int {
	switch {
	case grams <= 500:
		return 850
	case grams <= 1000:
		return 1150
	case grams <= 2000:
		return 1450
	case grams <= 5000:
		return 2250
	case grams <= 10000:
		return 3700
	case grams <= 20000:
		return 4900
	}
	return 6150
}

// MoroccoReturn is the price in cents of a returned parcel to Morocco.
func MoroccoReturn(grams int) int {
	switch {
	case grams <= 500:
		return 500
	case grams <= 1000:
		return 750
	case grams <= 2000:
		return 1250
	case grams <= 5000:
		return 2100
	case grams <= 10000:
		return 3450
	case grams <= 20000:
		return 5250
	}
	return 8350
}

// NepalStandard is the price in cents of a standard parcel to Nepal.
func NepalStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1750
	case grams <= 1000:
		return 2500
	case grams <= 2000:
		return 4100
	case grams <= 5000:
		return 5950
	case grams <= 10000:
		return 9300
	case grams <= 20000:
		return 13650
	}
	return 21100
}

// NepalExpress is the price in cents of an express parcel to Nepal.
func NepalExpress(grams int) int {
	switch {
	case grams <= 500:
		return 3350
	case grams <= 1000:
		return 5600
	case grams <= 2000:
		return 8550
	case grams <= 5000:
		return 11050
	case grams <= 10000:
		return 13800
	case grams <= 20000:
		return 18400
	}
	return 30400
}

// NepalOvernight is the price in cents of an overnight parcel to Nepal.
func NepalOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 5500
	case grams <= 1000:
		return 8750
	case grams <= 2000:
		return 13700
	case grams <= 5000:
		return 17450
	case grams <= 10000:
		return 27400
	case grams <= 20000:
		return 45200
	}
	return 75300
}

// NepalFreight is the price in cents of a freight shipment to Nepal.
func NepalFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2500
	case grams <= 1000:
		return 4050
	case grams <= 2000:
		return 6850
	case grams <= 5000:
		return 8850
	case grams <= 10000:
		return 12750
	case grams <= 20000:
		return 17900
	}
	return 27900
}

// NepalReturn is the price in cents of a returned parcel to Nepal.
func NepalReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1400
	case grams <= 1000:
		return 1850
	case grams <= 2000:
		return 3100
	case grams <= 5000:
		return 5250
	case grams <= 10000:
		return 6700
	case grams <= 20000:
		return 10200
	}
	return 14350
}

// NetherlandsStandard is the price in cents of a standard parcel to Netherlands.
func NetherlandsStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1700
	case grams <= 1000:
		return 2500
	case grams <= 2000:
		return 3700
	case grams <= 5000:
		return 5700
	case grams <= 10000:
		return 7600
	case grams <= 20000:
		return 11850
	}
	return 18000
}

// NetherlandsExpress is the price in cents of an express parcel to Netherlands.
func NetherlandsExpress(grams int) int {
	switch {
	case grams <= 500:
		return 3250
	case grams <= 1000:
		return 4100
	case grams <= 2000:
		return 6550
	case grams <= 5000:
		return 10700
	case grams <= 10000:
		return 16850
	case grams <= 20000:
		return 22300
	}
	return 29250
}

// NetherlandsOvernight is the price in cents of an overnight parcel to Netherlands.
func NetherlandsOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 5350
	case grams <= 1000:
		return 8750
	case grams <= 2000:
		return 14200
	case grams <= 5000:
		return 22150
	case grams <= 10000:
		return 31900
	case grams <= 20000:
		return 42500
	}
	return 65950
}

// NetherlandsFreight is the price in cents of a freight shipment to Netherlands.
func NetherlandsFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2400
	case grams <= 1000:
		return 3650
	case grams <= 2000:
		return 5250
	case grams <= 5000:
		return 7900
	case grams <= 10000:
		return 10650
	case grams <= 20000:
		return 17000
	}
	return 26100
}

// NetherlandsReturn is the price in cents of a returned parcel to Netherlands.
func NetherlandsReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1400
	case grams <= 1000:
		return 1750
	case grams <= 2000:
		return 2650
	case grams <= 5000:
		return 4050
	case grams <= 10000:
		return 5600
	case grams <= 20000:
		return 7050
	}
	return 12000
}

// NorwayStandard is the price in cents of a standard parcel to Norway.
func NorwayStandard(grams int) int {
	switch {
	case grams <= 500:
		return 750
	case grams <= 1000:
		return 1250
	case grams <= 2000:
		return 1900
	case grams <= 5000:
		return 2500
	case grams <= 10000:
		return 3900
	case grams <= 20000:
		return 5900
	}
	return 7800
}

// NorwayExpress is the price in cents of an express parcel to Norway.
func NorwayExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1450
	case grams <= 1000:
		return 2250
	case grams <= 2000:
		return 3800
	case grams <= 5000:
		return 7200
	case grams <= 10000:
		return 8900
	case grams <= 20000:
		return 10450
	}
	return 16300
}

// NorwayOvernight is the price in cents of an overnight parcel to Norway.
func NorwayOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 2400
	case grams <= 1000:
		return 4000
	case grams <= 2000:
		return 5700
	case grams <= 5000:
		return 9000
	case grams <= 10000:
		return 14050
	case grams <= 20000:
		return 17950
	}
	return 25100
}

// NorwayFreight is the price in cents of a freight shipment to Norway.
func NorwayFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1100
	case grams <= 1000:
		return 1800
	case grams <= 2000:
		return 2550
	case grams <= 5000:
		return 4250
	case grams <= 10000:
		return 6500
	case grams <= 20000:
		return 8200
	}
	return 14050
}

// NorwayReturn is the price in cents of a returned parcel to Norway.
func NorwayReturn(grams int) int {
	switch {
	case grams <= 500:
		return 600
	case grams <= 1000:
		return 1000
	case grams <= 2000:
		return 1450
	case grams <= 5000:
		return 1900
	case grams <= 10000:
		return 2600
	case grams <= 20000:
		return 4100
	}
	return 5500
}

// PeruStandard is the price in cents of a standard parcel to Peru.
func PeruStandard(grams int) int {
	switch {
	case grams <= 500:
		return 700
	case grams <= 1000:
		return 850
	case grams <= 2000:
		return 1150
	case grams <= 5000:
		return 1500
	case grams <= 10000:
		return 2500
	case grams <= 20000:
		return 3700
	}
	return 4950
}

// PeruExpress is the price in cents of an express parcel to Peru.
func PeruExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1300
	case grams <= 1000:
		return 2050
	case grams <= 2000:
		return 2750
	case grams <= 5000:
		return 3750
	case grams <= 10000:
		return 6200
	case grams <= 20000:
		return 8250
	}
	return 13450
}

// PeruOvernight is the price in cents of an overnight parcel to Peru.
func PeruOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 2100
	case grams <= 1000:
		return 3000
	case grams <= 2000:
		return 5000
	case grams <= 5000:
		return 6950
	case grams <= 10000:
		return 10750
	case grams <= 20000:
		return 16950
	}
	return 24400
}

// PeruFreight is the price in cents of a freight shipment to Peru.
func PeruFreight(grams int) int {
	switch {
	case grams <= 500:
		return 950
	case grams <= 1000:
		return 1350
	case grams <= 2000:
		return 1850
	case grams <= 5000:
		return 2450
	case grams <= 10000:
		return 3200
	case grams <= 20000:
		return 5150
	}
	return 7400
}

// PeruReturn is the price in cents of a returned parcel to Peru.
func PeruReturn(grams int) int {
	switch {
	case grams <= 500:
		return 550
	case grams <= 1000:
		return 750
	case grams <= 2000:
		return 1050
	case grams <= 5000:
		return 1300
	case grams <= 10000:
		return 2000
	case grams <= 20000:
		return 2900
	}
	return 4750
}

// PhilippinesStandard is the price in cents of a standard parcel to Philippines.
func PhilippinesStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 1650
	case grams <= 2000:
		return 2400
	case grams <= 5000:
		return 3150
	case grams <= 10000:
		return 4000
	case grams <= 20000:
		return 5800
	}
	return 8750
}

// PhilippinesExpress is the price in cents of an express parcel to Philippines.
func PhilippinesExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2250
	case grams <= 1000:
		return 3200
	case grams <= 2000:
		return 4550
	case grams <= 5000:
		return 6500
	case grams <= 10000:
		return 10400
	case grams <= 20000:
		return 16450
	}
	return 24350
}

// PhilippinesOvernight is the price in cents of an overnight parcel to Philippines.
func PhilippinesOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3650
	case grams <= 1000:
		return 5100
	case grams <= 2000:
		return 7900
	case grams <= 5000:
		return 11400
	case grams <= 10000:
		return 17000
	case grams <= 20000:
		return 23200
	}
	return 34700
}

// PhilippinesFreight is the price in cents of a freight shipment to Philippines.
func PhilippinesFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1650
	case grams <= 1000:
		return 2450
	case grams <= 2000:
		return 4150
	case grams <= 5000:
		return 6850
	case grams <= 10000:
		return 8800
	case grams <= 20000:
		return 13550
	}
	return 18200
}

// PhilippinesReturn is the price in cents of a returned parcel to Philippines.
func PhilippinesReturn(grams int) int {
	switch {
	case grams <= 500:
		return 950
	case grams <= 1000:
		return 1350
	case grams <= 2000:
		return 1800
	case grams <= 5000:
		return 2350
	case grams <= 10000:
		return 3850
	case grams <= 20000:
		return 4850
	}
	return 6300
}

// PolandStandard is the price in cents of a standard parcel to Poland.
func PolandStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1450
	case grams <= 1000:
		return 2500
	case grams <= 2000:
		return 3250
	case grams <= 5000:
		return 4900
	case grams <= 10000:
		return 7500
	case grams <= 20000:
		return 10500
	}
	return 14600
}

// PolandExpress is the price in cents of an express parcel to Poland.
func PolandExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2800
	case grams <= 1000:
		return 3700
	case grams <= 2000:
		return 5850
	case grams <= 5000:
		return 8750
	case grams <= 10000:
		return 13750
	case grams <= 20000:
		return 20850
	}
	return 34000
}

// PolandOvernight is the price in cents of an overnight parcel to Poland.
func PolandOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4550
	case grams <= 1000:
		return 6000
	case grams <= 2000:
		return 8900
	case grams <= 5000:
		return 12850
	case grams <= 10000:
		return 18200
	case grams <= 20000:
		return 27950
	}
	return 36450
}

// PolandFreight is the price in cents of a freight shipment to Poland.
func PolandFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2050
	case grams <= 1000:
		return 3400
	case grams <= 2000:
		return 5450
	case grams <= 5000:
		return 7700
	case grams <= 10000:
		return 12400
	case grams <= 20000:
		return 16700
	}
	return 21050
}

// PolandReturn is the price in cents of a returned parcel to Poland.
func PolandReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 1750
	case grams <= 2000:
		return 2450
	case grams <= 5000:
		return 3950
	case grams <= 10000:
		return 6350
	case grams <= 20000:
		return 9200
	}
	return 15600
}

// PortugalStandard is the price in cents of a standard parcel to Portugal.
func PortugalStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1000
	case grams <= 1000:
		return 1650
	case grams <= 2000:
		return 2350
	case grams <= 5000:
		return 3950
	case grams <= 10000:
		return 5550
	case grams <= 20000:
		return 8050
	}
	return 11550
}

// PortugalExpress is the price in cents of an express parcel to Portugal.
func PortugalExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1900
	case grams <= 1000:
		return 3200
	case grams <= 2000:
		return 4500
	case grams <= 5000:
		return 7500
	case grams <= 10000:
		return 10150
	case grams <= 20000:
		return 16850
	}
	return 28100
}

// PortugalOvernight is the price in cents of an overnight parcel to Portugal.
func PortugalOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3150
	case grams <= 1000:
		return 4950
	case grams <= 2000:
		return 6550
	case grams <= 5000:
		return 8950
	case grams <= 10000:
		return 11500
	case grams <= 20000:
		return 18150
	}
	return 25400
}

// PortugalFreight is the price in cents of a freight shipment to Portugal.
func PortugalFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1400
	case grams <= 1000:
		return 2100
	case grams <= 2000:
		return 2800
	case grams <= 5000:
		return 3750
	case grams <= 10000:
		return 5250
	case grams <= 20000:
		return 7250
	}
	return 11300
}

// PortugalReturn is the price in cents of a returned parcel to Portugal.
func PortugalReturn(grams int) int {
	switch {
	case grams <= 500:
		return 800
	case grams <= 1000:
		return 1150
	case grams <= 2000:
		return 1600
	case grams <= 5000:
		return 2350
	case grams <= 10000:
		return 3450
	case grams <= 20000:
		return 5500
	}
	return 7500
}

// RomaniaStandard is the price in cents of a standard parcel to Romania.
func RomaniaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 650
	case grams <= 1000:
		return 1050
	case grams <= 2000:
		return 1550
	case grams <= 5000:
		return 2550
	case grams <= 10000:
		return 4300
	case grams <= 20000:
		return 5550
	}
	return 8100
}

// RomaniaExpress is the price in cents of an express parcel to Romania.
func RomaniaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1250
	case grams <= 1000:
		return 2050
	case grams <= 2000:
		return 2650
	case grams <= 5000:
		return 4350
	case grams <= 10000:
		return 6200
	case grams <= 20000:
		return 8400
	}
	return 13100
}

// RomaniaOvernight is the price in cents of an overnight parcel to Romania.
func RomaniaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 2000
	case grams <= 1000:
		return 3400
	case grams <= 2000:
		return 5750
	case grams <= 5000:
		return 9150
	case grams <= 10000:
		return 11800
	case grams <= 20000:
		return 19750
	}
	return 29750
}

// RomaniaFreight is the price in cents of a freight shipment to Romania.
func RomaniaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 900
	case grams <= 1000:
		return 1400
	case grams <= 2000:
		return 2050
	case grams <= 5000:
		return 3050
	case grams <= 10000:
		return 4600
	case grams <= 20000:
		return 7450
	}
	return 11700
}

// RomaniaReturn is the price in cents of a returned parcel to Romania.
func RomaniaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 500
	case grams <= 1000:
		return 800
	case grams <= 2000:
		return 1300
	case grams <= 5000:
		return 1900
	case grams <= 10000:
		return 2600
	case grams <= 20000:
		return 3850
	}
	return 6250
}

// SenegalStandard is the price in cents of a standard parcel to Senegal.
func SenegalStandard(grams int) int {
	switch {
	case grams <= 500:
		return 900
	case grams <= 1000:
		return 1350
	case grams <= 2000:
		return 1850
	case grams <= 5000:
		return 3100
	case grams <= 10000:
		return 4850
	case grams <= 20000:
		return 6650
	}
	return 9600
}

// SenegalExpress is the price in cents of an express parcel to Senegal.
func SenegalExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1700
	case grams <= 1000:
		return 2350
	case grams <= 2000:
		return 3250
	case grams <= 5000:
		return 4400
	case grams <= 10000:
		return 6950
	case grams <= 20000:
		return 8900
	}
	return 11300
}

// SenegalOvernight is the price in cents of an overnight parcel to Senegal.
func SenegalOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 2800
	case grams <= 1000:
		return 3500
	case grams <= 2000:
		return 5750
	case grams <= 5000:
		return 7200
	case grams <= 10000:
		return 9950
	case grams <= 20000:
		return 13100
	}
	return 19900
}

// SenegalFreight is the price in cents of a freight shipment to Senegal.
func SenegalFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1250
	case grams <= 1000:
		return 2150
	case grams <= 2000:
		return 3100
	case grams <= 5000:
		return 4100
	case grams <= 10000:
		return 6750
	case grams <= 20000:
		return 9600
	}
	return 12100
}

// SenegalReturn is the price in cents of a returned parcel to Senegal.
func SenegalReturn(grams int) int {
	switch {
	case grams <= 500:
		return 700
	case grams <= 1000:
		return 1150
	case grams <= 2000:
		return 1450
	case grams <= 5000:
		return 1950
	case grams <= 10000:
		return 2650
	case grams <= 20000:
		return 3500
	}
	return 5750
}

// SerbiaStandard is the price in cents of a standard parcel to Serbia.
func SerbiaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1450
	case grams <= 1000:
		return 2100
	case grams <= 2000:
		return 2900
	case grams <= 5000:
		return 4900
	case grams <= 10000:
		return 6150
	case grams <= 20000:
		return 10050
	}
	return 15350
}

// SerbiaExpress is the price in cents of an express parcel to Serbia.
func SerbiaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2800
	case grams <= 1000:
		return 4600
	case grams <= 2000:
		return 7700
	case grams <= 5000:
		return 10150
	case grams <= 10000:
		return 15500
	case grams <= 20000:
		return 25500
	}
	return 42350
}

// SerbiaOvernight is the price in cents of an overnight parcel to Serbia.
func SerbiaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4550
	case grams <= 1000:
		return 6800
	case grams <= 2000:
		return 9500
	case grams <= 5000:
		return 15600
	case grams <= 10000:
		return 26350
	case grams <= 20000:
		return 43600
	}
	return 64300
}

// SerbiaFreight is the price in cents of a freight shipment to Serbia.
func SerbiaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2050
	case grams <= 1000:
		return 3100
	case grams <= 2000:
		return 4000
	case grams <= 5000:
		return 5400
	case grams <= 10000:
		return 6900
	case grams <= 20000:
		return 9750
	}
	return 16550
}

// SerbiaReturn is the price in cents of a returned parcel to Serbia.
func SerbiaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 1800
	case grams <= 2000:
		return 2800
	case grams <= 5000:
		return 4400
	case grams <= 10000:
		return 5500
	case grams <= 20000:
		return 8950
	}
	return 13400
}

// SingaporeStandard is the price in cents of a standard parcel to Singapore.
func SingaporeStandard(grams int) int {
	switch {
	case grams <= 500:
		return 650
	case grams <= 1000:
		return 900
	case grams <= 2000:
		return 1550
	case grams <= 5000:
		return 2450
	case grams <= 10000:
		return 3350
	case grams <= 20000:
		return 5350
	}
	return 7600
}

// SingaporeExpress is the price in cents of an express parcel to Singapore.
func SingaporeExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 1650
	case grams <= 2000:
		return 2050
	case grams <= 5000:
		return 3300
	case grams <= 10000:
		return 4900
	case grams <= 20000:
		return 6450
	}
	return 9250
}

// SingaporeOvernight is the price in cents of an overnight parcel to Singapore.
func SingaporeOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 1950
	case grams <= 1000:
		return 3000
	case grams <= 2000:
		return 3900
	case grams <= 5000:
		return 4950
	case grams <= 10000:
		return 6500
	case grams <= 20000:
		return 10250
	}
	return 15150
}

// SingaporeFreight is the price in cents of a freight shipment to Singapore.
func SingaporeFreight(grams int) int {
	switch {
	case grams <= 500:
		return 900
	case grams <= 1000:
		return 1150
	case grams <= 2000:
		return 1800
	case grams <= 5000:
		return 2950
	case grams <= 10000:
		return 3900
	case grams <= 20000:
		return 5400
	}
	return 8600
}

// SingaporeReturn is the price in cents of a returned parcel to Singapore.
func SingaporeReturn(grams int) int {
	switch {
	case grams <= 500:
		return 500
	case grams <= 1000:
		return 700
	case grams <= 2000:
		return 1000
	case grams <= 5000:
		return 1400
	case grams <= 10000:
		return 2400
	case grams <= 20000:
		return 3600
	}
	return 5900
}

// SlovakiaStandard is the price in cents of a standard parcel to Slovakia.
func SlovakiaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1000
	case grams <= 1000:
		return 1250
	case grams <= 2000:
		return 1750
	case grams <= 5000:
		return 2700
	case grams <= 10000:
		return 3900
	case grams <= 20000:
		return 6200
	}
	return 8950
}

// SlovakiaExpress is the price in cents of an express parcel to Slovakia.
func SlovakiaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1850
	case grams <= 1000:
		return 3050
	case grams <= 2000:
		return 4850
	case grams <= 5000:
		return 7650
	case grams <= 10000:
		return 12700
	case grams <= 20000:
		return 16700
	}
	return 21200
}

// SlovakiaOvernight is the price in cents of an overnight parcel to Slovakia.
func SlovakiaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3050
	case grams <= 1000:
		return 4250
	case grams <= 2000:
		return 6800
	case grams <= 5000:
		return 11100
	case grams <= 10000:
		return 17600
	case grams <= 20000:
		return 23800
	}
	return 31900
}

// SlovakiaFreight is the price in cents of a freight shipment to Slovakia.
func SlovakiaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1350
	case grams <= 1000:
		return 2050
	case grams <= 2000:
		return 2800
	case grams <= 5000:
		return 4650
	case grams <= 10000:
		return 7150
	case grams <= 20000:
		return 11650
	}
	return 16550
}

// SlovakiaReturn is the price in cents of a returned parcel to Slovakia.
func SlovakiaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 800
	case grams <= 1000:
		return 1200
	case grams <= 2000:
		return 1650
	case grams <= 5000:
		return 2700
	case grams <= 10000:
		return 4350
	case grams <= 20000:
		return 6200
	}
	return 10150
}

// SloveniaStandard is the price in cents of a standard parcel to Slovenia.
func SloveniaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1300
	case grams <= 1000:
		return 2100
	case grams <= 2000:
		return 3100
	case grams <= 5000:
		return 4450
	case grams <= 10000:
		return 6550
	case grams <= 20000:
		return 10400
	}
	return 16300
}

// SloveniaExpress is the price in cents of an express parcel to Slovenia.
func SloveniaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2450
	case grams <= 1000:
		return 3150
	case grams <= 2000:
		return 4700
	case grams <= 5000:
		return 6050
	case grams <= 10000:
		return 8250
	case grams <= 20000:
		return 10550
	}
	return 17600
}

// SloveniaOvernight is the price in cents of an overnight parcel to Slovenia.
func SloveniaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4050
	case grams <= 1000:
		return 5500
	case grams <= 2000:
		return 8250
	case grams <= 5000:
		return 12650
	case grams <= 10000:
		return 16550
	case grams <= 20000:
		return 23000
	}
	return 32300
}

// SloveniaFreight is the price in cents of a freight shipment to Slovenia.
func SloveniaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1800
	case grams <= 1000:
		return 3000
	case grams <= 2000:
		return 4600
	case grams <= 5000:
		return 7650
	case grams <= 10000:
		return 12600
	case grams <= 20000:
		return 16550
	}
	return 28100
}

// SloveniaReturn is the price in cents of a returned parcel to Slovenia.
func SloveniaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1050
	case grams <= 1000:
		return 1600
	case grams <= 2000:
		return 2400
	case grams <= 5000:
		return 3100
	case grams <= 10000:
		return 4200
	case grams <= 20000:
		return 5650
	}
	return 7200
}

// SpainStandard is the price in cents of a standard parcel to Spain.
func SpainStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1000
	case grams <= 1000:
		return 1350
	case grams <= 2000:
		return 1900
	case grams <= 5000:
		return 2450
	case grams <= 10000:
		return 3400
	case grams <= 20000:
		return 5350
	}
	return 8250
}

// SpainExpress is the price in cents of an express parcel to Spain.
func SpainExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1900
	case grams <= 1000:
		return 3200
	case grams <= 2000:
		return 4400
	case grams <= 5000:
		return 7050
	case grams <= 10000:
		return 11100
	case grams <= 20000:
		return 17950
	}
	return 24950
}

// SpainOvernight is the price in cents of an overnight parcel to Spain.
func SpainOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3100
	case grams <= 1000:
		return 4100
	case grams <= 2000:
		return 5950
	case grams <= 5000:
		return 8700
	case grams <= 10000:
		return 11300
	case grams <= 20000:
		return 15650
	}
	return 23500
}

// SpainFreight is the price in cents of a freight shipment to Spain.
func SpainFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1400
	case grams <= 1000:
		return 2250
	case grams <= 2000:
		return 3750
	case grams <= 5000:
		return 5400
	case grams <= 10000:
		return 7550
	case grams <= 20000:
		return 12750
	}
	return 17150
}

// SpainReturn is the price in cents of a returned parcel to Spain.
func SpainReturn(grams int) int {
	switch {
	case grams <= 500:
		return 800
	case grams <= 1000:
		return 1050
	case grams <= 2000:
		return 1450
	case grams <= 5000:
		return 2450
	case grams <= 10000:
		return 3850
	case grams <= 20000:
		return 4950
	}
	return 6200
}

// SwedenStandard is the price in cents of a standard parcel to Sweden.
func SwedenStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1300
	case grams <= 1000:
		return 1800
	case grams <= 2000:
		return 2600
	case grams <= 5000:
		return 4000
	case grams <= 10000:
		return 5500
	case grams <= 20000:
		return 7000
	}
	return 9850
}

// SwedenExpress is the price in cents of an express parcel to Sweden.
func SwedenExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2450
	case grams <= 1000:
		return 3750
	case grams <= 2000:
		return 4750
	case grams <= 5000:
		return 6600
	case grams <= 10000:
		return 11150
	case grams <= 20000:
		return 14050
	}
	return 25850
}

// SwedenOvernight is the price in cents of an overnight parcel to Sweden.
func SwedenOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 3950
	case grams <= 1000:
		return 5150
	case grams <= 2000:
		return 7150
	case grams <= 5000:
		return 11600
	case grams <= 10000:
		return 16200
	case grams <= 20000:
		return 27300
	}
	return 39300
}

// SwedenFreight is the price in cents of a freight shipment to Sweden.
func SwedenFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1800
	case grams <= 1000:
		return 2550
	case grams <= 2000:
		return 3600
	case grams <= 5000:
		return 5100
	case grams <= 10000:
		return 7850
	case grams <= 20000:
		return 10550
	}
	return 13950
}

// SwedenReturn is the price in cents of a returned parcel to Sweden.
func SwedenReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1000
	case grams <= 1000:
		return 1500
	case grams <= 2000:
		return 2400
	case grams <= 5000:
		return 3050
	case grams <= 10000:
		return 5000
	case grams <= 20000:
		return 6700
	}
	return 10900
}

// SwitzerlandStandard is the price in cents of a standard parcel to Switzerland.
func SwitzerlandStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1600
	case grams <= 1000:
		return 2500
	case grams <= 2000:
		return 4150
	case grams <= 5000:
		return 6800
	case grams <= 10000:
		return 10250
	case grams <= 20000:
		return 14200
	}
	return 21600
}

// SwitzerlandExpress is the price in cents of an express parcel to Switzerland.
func SwitzerlandExpress(grams int) int {
	switch {
	case grams <= 500:
		return 3050
	case grams <= 1000:
		return 4100
	case grams <= 2000:
		return 5750
	case grams <= 5000:
		return 7500
	case grams <= 10000:
		return 11550
	case grams <= 20000:
		return 17900
	}
	return 25450
}

// SwitzerlandOvernight is the price in cents of an overnight parcel to Switzerland.
func SwitzerlandOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4950
	case grams <= 1000:
		return 7900
	case grams <= 2000:
		return 11100
	case grams <= 5000:
		return 16200
	case grams <= 10000:
		return 20350
	case grams <= 20000:
		return 26950
	}
	return 42000
}

// SwitzerlandFreight is the price in cents of a freight shipment to Switzerland.
func SwitzerlandFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2250
	case grams <= 1000:
		return 3050
	case grams <= 2000:
		return 4400
	case grams <= 5000:
		return 5650
	case grams <= 10000:
		return 7900
	case grams <= 20000:
		return 12050
	}
	return 20350
}

// SwitzerlandReturn is the price in cents of a returned parcel to Switzerland.
func SwitzerlandReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1300
	case grams <= 1000:
		return 1600
	case grams <= 2000:
		return 2250
	case grams <= 5000:
		return 3350
	case grams <= 10000:
		return 5650
	case grams <= 20000:
		return 8550
	}
	return 13800
}

// TaiwanStandard is the price in cents of a standard parcel to Taiwan.
func TaiwanStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1400
	case grams <= 1000:
		return 2300
	case grams <= 2000:
		return 3200
	case grams <= 5000:
		return 4700
	case grams <= 10000:
		return 6950
	case grams <= 20000:
		return 10600
	}
	return 17400
}

// TaiwanExpress is the price in cents of an express parcel to Taiwan.
func TaiwanExpress(grams int) int {
	switch {
	case grams <= 500:
		return 2650
	case grams <= 1000:
		return 3800
	case grams <= 2000:
		return 5850
	case grams <= 5000:
		return 9550
	case grams <= 10000:
		return 13300
	case grams <= 20000:
		return 18700
	}
	return 24550
}

// TaiwanOvernight is the price in cents of an overnight parcel to Taiwan.
func TaiwanOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 4300
	case grams <= 1000:
		return 6050
	case grams <= 2000:
		return 8500
	case grams <= 5000:
		return 11950
	case grams <= 10000:
		return 17650
	case grams <= 20000:
		return 25850
	}
	return 43250
}

// TaiwanFreight is the price in cents of a freight shipment to Taiwan.
func TaiwanFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1950
	case grams <= 1000:
		return 2950
	case grams <= 2000:
		return 4550
	case grams <= 5000:
		return 7550
	case grams <= 10000:
		return 10950
	case grams <= 20000:
		return 17050
	}
	return 21700
}

// TaiwanReturn is the price in cents of a returned parcel to Taiwan.
func TaiwanReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1100
	case grams <= 1000:
		return 1500
	case grams <= 2000:
		return 2100
	case grams <= 5000:
		return 2650
	case grams <= 10000:
		return 3600
	case grams <= 20000:
		return 5200
	}
	return 7000
}

// ThailandStandard is the price in cents of a standard parcel to Thailand.
func ThailandStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1750
	case grams <= 1000:
		return 2700
	case grams <= 2000:
		return 4450
	case grams <= 5000:
		return 6300
	case grams <= 10000:
		return 9600
	case grams <= 20000:
		return 12300
	}
	return 16950
}

// ThailandExpress is the price in cents of an express parcel to Thailand.
func ThailandExpress(grams int) int {
	switch {
	case grams <= 500:
		return 3300
	case grams <= 1000:
		return 5100
	case grams <= 2000:
		return 6900
	case grams <= 5000:
		return 10650
	case grams <= 10000:
		return 16100
	case grams <= 20000:
		return 22350
	}
	return 29200
}

// ThailandOvernight is the price in cents of an overnight parcel to Thailand.
func ThailandOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 5350
	case grams <= 1000:
		return 7700
	case grams <= 2000:
		return 11650
	case grams <= 5000:
		return 19700
	case grams <= 10000:
		return 33350
	case grams <= 20000:
		return 51650
	}
	return 86600
}

// ThailandFreight is the price in cents of a freight shipment to Thailand.
func ThailandFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2400
	case grams <= 1000:
		return 3600
	case grams <= 2000:
		return 4900
	case grams <= 5000:
		return 6600
	case grams <= 10000:
		return 10800
	case grams <= 20000:
		return 13600
	}
	return 18150
}

// ThailandReturn is the price in cents of a returned parcel to Thailand.
func ThailandReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1400
	case grams <= 1000:
		return 1900
	case grams <= 2000:
		return 2600
	case grams <= 5000:
		return 3850
	case grams <= 10000:
		return 5150
	case grams <= 20000:
		return 6550
	}
	return 10250
}

// TunisiaStandard is the price in cents of a standard parcel to Tunisia.
func TunisiaStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1750
	case grams <= 1000:
		return 2650
	case grams <= 2000:
		return 4300
	case grams <= 5000:
		return 6500
	case grams <= 10000:
		return 8850
	case grams <= 20000:
		return 14100
	}
	return 19850
}

// TunisiaExpress is the price in cents of an express parcel to Tunisia.
func TunisiaExpress(grams int) int {
	switch {
	case grams <= 500:
		return 3300
	case grams <= 1000:
		return 4450
	case grams <= 2000:
		return 6850
	case grams <= 5000:
		return 10750
	case grams <= 10000:
		return 18150
	case grams <= 20000:
		return 27750
	}
	return 39350
}

// TunisiaOvernight is the price in cents of an overnight parcel to Tunisia.
func TunisiaOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 5400
	case grams <= 1000:
		return 8700
	case grams <= 2000:
		return 13800
	case grams <= 5000:
		return 18350
	case grams <= 10000:
		return 23800
	case grams <= 20000:
		return 37950
	}
	return 63750
}

// TunisiaFreight is the price in cents of a freight shipment to Tunisia.
func TunisiaFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2450
	case grams <= 1000:
		return 3150
	case grams <= 2000:
		return 4050
	case grams <= 5000:
		return 5700
	case grams <= 10000:
		return 7600
	case grams <= 20000:
		return 11400
	}
	return 16200
}

// TunisiaReturn is the price in cents of a returned parcel to Tunisia.
func TunisiaReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1400
	case grams <= 1000:
		return 1850
	case grams <= 2000:
		return 2550
	case grams <= 5000:
		return 3400
	case grams <= 10000:
		return 4800
	case grams <= 20000:
		return 6450
	}
	return 9800
}

// TurkeyStandard is the price in cents of a standard parcel to Turkey.
func TurkeyStandard(grams int) int {
	switch {
	case grams <= 500:
		return 850
	case grams <= 1000:
		return 1300
	case grams <= 2000:
		return 1900
	case grams <= 5000:
		return 3050
	case grams <= 10000:
		return 4600
	case grams <= 20000:
		return 7400
	}
	return 11700
}

// TurkeyExpress is the price in cents of an express parcel to Turkey.
func TurkeyExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1650
	case grams <= 1000:
		return 2350
	case grams <= 2000:
		return 3850
	case grams <= 5000:
		return 5450
	case grams <= 10000:
		return 7700
	case grams <= 20000:
		return 12750
	}
	return 16350
}

// TurkeyOvernight is the price in cents of an overnight parcel to Turkey.
func TurkeyOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 2700
	case grams <= 1000:
		return 3400
	case grams <= 2000:
		return 5300
	case grams <= 5000:
		return 7000
	case grams <= 10000:
		return 10700
	case grams <= 20000:
		return 16700
	}
	return 27750
}

// TurkeyFreight is the price in cents of a freight shipment to Turkey.
func TurkeyFreight(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 1800
	case grams <= 2000:
		return 2700
	case grams <= 5000:
		return 4250
	case grams <= 10000:
		return 6700
	case grams <= 20000:
		return 11300
	}
	return 15650
}

// TurkeyReturn is the price in cents of a returned parcel to Turkey.
func TurkeyReturn(grams int) int {
	switch {
	case grams <= 500:
		return 700
	case grams <= 1000:
		return 1200
	case grams <= 2000:
		return 1600
	case grams <= 5000:
		return 2100
	case grams <= 10000:
		return 3400
	case grams <= 20000:
		return 5550
	}
	return 7300
}

// UkraineStandard is the price in cents of a standard parcel to Ukraine.
func UkraineStandard(grams int) int {
	switch {
	case grams <= 500:
		return 650
	case grams <= 1000:
		return 950
	case grams <= 2000:
		return 1150
	case grams <= 5000:
		return 1900
	case grams <= 10000:
		return 3050
	case grams <= 20000:
		return 4800
	}
	return 8100
}

// UkraineExpress is the price in cents of an express parcel to Ukraine.
func UkraineExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 1650
	case grams <= 2000:
		return 2200
	case grams <= 5000:
		return 3400
	case grams <= 10000:
		return 4550
	case grams <= 20000:
		return 6400
	}
	return 8750
}

// UkraineOvernight is the price in cents of an overnight parcel to Ukraine.
func UkraineOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 1950
	case grams <= 1000:
		return 3300
	case grams <= 2000:
		return 4350
	case grams <= 5000:
		return 6800
	case grams <= 10000:
		return 9750
	case grams <= 20000:
		return 12700
	}
	return 16600
}

// UkraineFreight is the price in cents of a freight shipment to Ukraine.
func UkraineFreight(grams int) int {
	switch {
	case grams <= 500:
		return 900
	case grams <= 1000:
		return 1300
	case grams <= 2000:
		return 1950
	case grams <= 5000:
		return 3300
	case grams <= 10000:
		return 4350
	case grams <= 20000:
		return 6300
	}
	return 9700
}

// UkraineReturn is the price in cents of a returned parcel to Ukraine.
func UkraineReturn(grams int) int {
	switch {
	case grams <= 500:
		return 500
	case grams <= 1000:
		return 700
	case grams <= 2000:
		return 1100
	case grams <= 5000:
		return 1500
	case grams <= 10000:
		return 2050
	case grams <= 20000:
		return 3150
	}
	return 4400
}

// UruguayStandard is the price in cents of a standard parcel to Uruguay.
func UruguayStandard(grams int) int {
	switch {
	case grams <= 500:
		return 650
	case grams <= 1000:
		return 1050
	case grams <= 2000:
		return 1800
	case grams <= 5000:
		return 2750
	case grams <= 10000:
		return 4300
	case grams <= 20000:
		return 6650
	}
	return 10300
}

// UruguayExpress is the price in cents of an express parcel to Uruguay.
func UruguayExpress(grams int) int {
	switch {
	case grams <= 500:
		return 1200
	case grams <= 1000:
		return 1900
	case grams <= 2000:
		return 2450
	case grams <= 5000:
		return 3150
	case grams <= 10000:
		return 4300
	case grams <= 20000:
		return 5950
	}
	return 9050
}

// UruguayOvernight is the price in cents of an overnight parcel to Uruguay.
func UruguayOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 2000
	case grams <= 1000:
		return 3000
	case grams <= 2000:
		return 5050
	case grams <= 5000:
		return 6800
	case grams <= 10000:
		return 9650
	case grams <= 20000:
		return 16250
	}
	return 21550
}

// UruguayFreight is the price in cents of a freight shipment to Uruguay.
func UruguayFreight(grams int) int {
	switch {
	case grams <= 500:
		return 900
	case grams <= 1000:
		return 1400
	case grams <= 2000:
		return 2000
	case grams <= 5000:
		return 3000
	case grams <= 10000:
		return 4700
	case grams <= 20000:
		return 7300
	}
	return 11100
}

// UruguayReturn is the price in cents of a returned parcel to Uruguay.
func UruguayReturn(grams int) int {
	switch {
	case grams <= 500:
		return 500
	case grams <= 1000:
		return 850
	case grams <= 2000:
		return 1400
	case grams <= 5000:
		return 2200
	case grams <= 10000:
		return 3700
	case grams <= 20000:
		return 4650
	}
	return 7250
}

// VietnamStandard is the price in cents of a standard parcel to Vietnam.
func VietnamStandard(grams int) int {
	switch {
	case grams <= 500:
		return 1600
	case grams <= 1000:
		return 2250
	case grams <= 2000:
		return 3750
	case grams <= 5000:
		return 6300
	case grams <= 10000:
		return 10600
	case grams <= 20000:
		return 17450
	}
	return 27350
}

// VietnamExpress is the price in cents of an express parcel to Vietnam.
func VietnamExpress(grams int) int {
	switch {
	case grams <= 500:
		return 3050
	case grams <= 1000:
		return 4600
	case grams <= 2000:
		return 7400
	case grams <= 5000:
		return 10350
	case grams <= 10000:
		return 16300
	case grams <= 20000:
		return 23850
	}
	return 30700
}

// VietnamOvernight is the price in cents of an overnight parcel to Vietnam.
func VietnamOvernight(grams int) int {
	switch {
	case grams <= 500:
		return 5000
	case grams <= 1000:
		return 8050
	case grams <= 2000:
		return 10250
	case grams <= 5000:
		return 14850
	case grams <= 10000:
		return 22750
	case grams <= 20000:
		return 36750
	}
	return 49900
}

// VietnamFreight is the price in cents of a freight shipment to Vietnam.
func VietnamFreight(grams int) int {
	switch {
	case grams <= 500:
		return 2250
	case grams <= 1000:
		return 3650
	case grams <= 2000:
		return 5700
	case grams <= 5000:
		return 8400
	case grams <= 10000:
		return 11300
	case grams <= 20000:
		return 18100
	}
	return 28650
}

// VietnamReturn is the price in cents of a returned parcel to Vietnam.
func VietnamReturn(grams int) int {
	switch {
	case grams <= 500:
		return 1300
	case grams <= 1000:
		return 2000
	case grams <= 2000:
		return 2700
	case grams <= 5000:
		return 3400
	case grams <= 10000:
		return 5500
	case grams <= 20000:
		return 7100
	}
	return 11000
}

// Rates has every price function by its name.
var Rates = map[string]func(grams int) int{
	"ArgentinaStandard":    ArgentinaStandard,
	"ArgentinaExpress":     ArgentinaExpress,
	"ArgentinaOvernight":   ArgentinaOvernight,
	"ArgentinaFreight":     ArgentinaFreight,
	"ArgentinaReturn":      ArgentinaReturn,
	"AustraliaStandard":    AustraliaStandard,
	"AustraliaExpress":     AustraliaExpress,
	"AustraliaOvernight":   AustraliaOvernight,
	"AustraliaFreight":     AustraliaFreight,
	"AustraliaReturn":      AustraliaReturn,
	"AustriaStandard":      AustriaStandard,
	"AustriaExpress":       AustriaExpress,
	"AustriaOvernight":     AustriaOvernight,
	"AustriaFreight":       AustriaFreight,
	"AustriaReturn":        AustriaReturn,
	"BelgiumStandard":      BelgiumStandard,
	"BelgiumExpress":       BelgiumExpress,
	"BelgiumOvernight":     BelgiumOvernight,
	"BelgiumFreight":       BelgiumFreight,
	"BelgiumReturn":        BelgiumReturn,
	"BrazilStandard":       BrazilStandard,
	"BrazilExpress":        BrazilExpress,
	"BrazilOvernight":      BrazilOvernight,
	"BrazilFreight":        BrazilFreight,
	"BrazilReturn":         BrazilReturn,
	"BulgariaStandard":     BulgariaStandard,
	"BulgariaExpress":      BulgariaExpress,
	"BulgariaOvernight":    BulgariaOvernight,
	"BulgariaFreight":      BulgariaFreight,
	"BulgariaReturn":       BulgariaReturn,
	"CanadaStandard":       CanadaStandard,
	"CanadaExpress":        CanadaExpress,
	"CanadaOvernight":      CanadaOvernight,
	"CanadaFreight":        CanadaFreight,
	"CanadaReturn":         CanadaReturn,
	"ChileStandard":        ChileStandard,
	"ChileExpress":         ChileExpress,
	"ChileOvernight":       ChileOvernight,
	"ChileFreight":         ChileFreight,
	"ChileReturn":          ChileReturn,
	"ColombiaStandard":     ColombiaStandard,
	"ColombiaExpress":      ColombiaExpress,
	"ColombiaOvernight":    ColombiaOvernight,
	"ColombiaFreight":      ColombiaFreight,
	"ColombiaReturn":       ColombiaReturn,
	"CroatiaStandard":      CroatiaStandard,
	"CroatiaExpress":       CroatiaExpress,
	"CroatiaOvernight":     CroatiaOvernight,
	"CroatiaFreight":       CroatiaFreight,
	"CroatiaReturn":        CroatiaReturn,
	"CyprusStandard":       CyprusStandard,
	"CyprusExpress":        CyprusExpress,
	"CyprusOvernight":      CyprusOvernight,
	"CyprusFreight":        CyprusFreight,
	"CyprusReturn":         CyprusReturn,
	"DenmarkStandard":      DenmarkStandard,
	"DenmarkExpress":       DenmarkExpress,
	"DenmarkOvernight":     DenmarkOvernight,
	"DenmarkFreight":       DenmarkFreight,
	"DenmarkReturn":        DenmarkReturn,
	"EcuadorStandard":      EcuadorStandard,
	"EcuadorExpress":       EcuadorExpress,
	"EcuadorOvernight":     EcuadorOvernight,
	"EcuadorFreight":       EcuadorFreight,
	"EcuadorReturn":        EcuadorReturn,
	"EgyptStandard":        EgyptStandard,
	"EgyptExpress":         EgyptExpress,
	"EgyptOvernight":       EgyptOvernight,
	"EgyptFreight":         EgyptFreight,
	"EgyptReturn":          EgyptReturn,
	"EstoniaStandard":      EstoniaStandard,
	"EstoniaExpress":       EstoniaExpress,
	"EstoniaOvernight":     EstoniaOvernight,
	"EstoniaFreight":       EstoniaFreight,
	"EstoniaReturn":        EstoniaReturn,
	"FinlandStandard":      FinlandStandard,
	"FinlandExpress":       FinlandExpress,
	"FinlandOvernight":     FinlandOvernight,
	"FinlandFreight":       FinlandFreight,
	"FinlandReturn":        FinlandReturn,
	"FranceStandard":       FranceStandard,
	"FranceExpress":        FranceExpress,
	"FranceOvernight":      FranceOvernight,
	"FranceFreight":        FranceFreight,
	"FranceReturn":         FranceReturn,
	"GeorgiaStandard":      GeorgiaStandard,
	"GeorgiaExpress":       GeorgiaExpress,
	"GeorgiaOvernight":     GeorgiaOvernight,
	"GeorgiaFreight":       GeorgiaFreight,
	"GeorgiaReturn":        GeorgiaReturn,
	"GermanyStandard":      GermanyStandard,
	"GermanyExpress":       GermanyExpress,
	"GermanyOvernight":     GermanyOvernight,
	"GermanyFreight":       GermanyFreight,
	"GermanyReturn":        GermanyReturn,
	"GreeceStandard":       GreeceStandard,
	"GreeceExpress":        GreeceExpress,
	"GreeceOvernight":      GreeceOvernight,
	"GreeceFreight":        GreeceFreight,
	"GreeceReturn":         GreeceReturn,
	"HungaryStandard":      HungaryStandard,
	"HungaryExpress":       HungaryExpress,
	"HungaryOvernight":     HungaryOvernight,
	"HungaryFreight":       HungaryFreight,
	"HungaryReturn":        HungaryReturn,
	"IcelandStandard":      IcelandStandard,
	"IcelandExpress":       IcelandExpress,
	"IcelandOvernight":     IcelandOvernight,
	"IcelandFreight":       IcelandFreight,
	"IcelandReturn":        IcelandReturn,
	"IndiaStandard":        IndiaStandard,
	"IndiaExpress":         IndiaExpress,
	"IndiaOvernight":       IndiaOvernight,
	"IndiaFreight":         IndiaFreight,
	"IndiaReturn":          IndiaReturn,
	"IndonesiaStandard":    IndonesiaStandard,
	"IndonesiaExpress":     IndonesiaExpress,
	"IndonesiaOvernight":   IndonesiaOvernight,
	"IndonesiaFreight":     IndonesiaFreight,
	"IndonesiaReturn":      IndonesiaReturn,
	"IrelandStandard":      IrelandStandard,
	"IrelandExpress":       IrelandExpress,
	"IrelandOvernight":     IrelandOvernight,
	"IrelandFreight":       IrelandFreight,
	"IrelandReturn":        IrelandReturn,
	"IsraelStandard":       IsraelStandard,
	"IsraelExpress":        IsraelExpress,
	"IsraelOvernight":      IsraelOvernight,
	"IsraelFreight":        IsraelFreight,
	"IsraelReturn":         IsraelReturn,
	"ItalyStandard":        ItalyStandard,
	"ItalyExpress":         ItalyExpress,
	"ItalyOvernight":       ItalyOvernight,
	"ItalyFreight":         ItalyFreight,
	"ItalyReturn":          ItalyReturn,
	"JapanStandard":        JapanStandard,
	"JapanExpress":         JapanExpress,
	"JapanOvernight":       JapanOvernight,
	"JapanFreight":         JapanFreight,
	"JapanReturn":          JapanReturn,
	"JordanStandard":       JordanStandard,
	"JordanExpress":        JordanExpress,
	"JordanOvernight":      JordanOvernight,
	"JordanFreight":        JordanFreight,
	"JordanReturn":         JordanReturn,
	"KenyaStandard":        KenyaStandard,
	"KenyaExpress":         KenyaExpress,
	"KenyaOvernight":       KenyaOvernight,
	"KenyaFreight":         KenyaFreight,
	"KenyaReturn":          KenyaReturn,
	"LatviaStandard":       LatviaStandard,
	"LatviaExpress":        LatviaExpress,
	"LatviaOvernight":      LatviaOvernight,
	"LatviaFreight":        LatviaFreight,
	"LatviaReturn":         LatviaReturn,
	"LithuaniaStandard":    LithuaniaStandard,
	"LithuaniaExpress":     LithuaniaExpress,
	"LithuaniaOvernight":   LithuaniaOvernight,
	"LithuaniaFreight":     LithuaniaFreight,
	"LithuaniaReturn":      LithuaniaReturn,
	"LuxembourgStandard":   LuxembourgStandard,
	"LuxembourgExpress":    LuxembourgExpress,
	"LuxembourgOvernight":  LuxembourgOvernight,
	"LuxembourgFreight":    LuxembourgFreight,
	"LuxembourgReturn":     LuxembourgReturn,
	"MalaysiaStandard":     MalaysiaStandard,
	"MalaysiaExpress":      MalaysiaExpress,
	"MalaysiaOvernight":    MalaysiaOvernight,
	"MalaysiaFreight":      MalaysiaFreight,
	"MalaysiaReturn":       MalaysiaReturn,
	"MaltaStandard":        MaltaStandard,
	"MaltaExpress":         MaltaExpress,
	"MaltaOvernight":       MaltaOvernight,
	"MaltaFreight":         MaltaFreight,
	"MaltaReturn":          MaltaReturn,
	"MexicoStandard":       MexicoStandard,
	"MexicoExpress":        MexicoExpress,
	"MexicoOvernight":      MexicoOvernight,
	"MexicoFreight":        MexicoFreight,
	"MexicoReturn":         MexicoReturn,
	"MoroccoStandard":      MoroccoStandard,
	"MoroccoExpress":       MoroccoExpress,
	"MoroccoOvernight":     MoroccoOvernight,
	"MoroccoFreight":       MoroccoFreight,
	"MoroccoReturn":        MoroccoReturn,
	"NepalStandard":        NepalStandard,
	"NepalExpress":         NepalExpress,
	"NepalOvernight":       NepalOvernight,
	"NepalFreight":         NepalFreight,
	"NepalReturn":          NepalReturn,
	"NetherlandsStandard":  NetherlandsStandard,
	"NetherlandsExpress":   NetherlandsExpress,
	"NetherlandsOvernight": NetherlandsOvernight,
	"NetherlandsFreight":   NetherlandsFreight,
	"NetherlandsReturn":    NetherlandsReturn,
	"NorwayStandard":       NorwayStandard,
	"NorwayExpress":        NorwayExpress,
	"NorwayOvernight":      NorwayOvernight,
	"NorwayFreight":        NorwayFreight,
	"NorwayReturn":         NorwayReturn,
	"PeruStandard":         PeruStandard,
	"PeruExpress":          PeruExpress,
	"PeruOvernight":        PeruOvernight,
	"PeruFreight":          PeruFreight,
	"PeruReturn":           PeruReturn,
	"PhilippinesStandard":  PhilippinesStandard,
	"PhilippinesExpress":   PhilippinesExpress,
	"PhilippinesOvernight": PhilippinesOvernight,
	"PhilippinesFreight":   PhilippinesFreight,
	"PhilippinesReturn":    PhilippinesReturn,
	"PolandStandard":       PolandStandard,
	"PolandExpress":        PolandExpress,
	"PolandOvernight":      PolandOvernight,
	"PolandFreight":        PolandFreight,
	"PolandReturn":         PolandReturn,
	"PortugalStandard":     PortugalStandard,
	"PortugalExpress":      PortugalExpress,
	"PortugalOvernight":    PortugalOvernight,
	"PortugalFreight":      PortugalFreight,
	"PortugalReturn":       PortugalReturn,
	"RomaniaStandard":      RomaniaStandard,
	"RomaniaExpress":       RomaniaExpress,
	"RomaniaOvernight":     RomaniaOvernight,
	"RomaniaFreight":       RomaniaFreight,
	"RomaniaReturn":        RomaniaReturn,
	"SenegalStandard":      SenegalStandard,
	"SenegalExpress":       SenegalExpress,
	"SenegalOvernight":     SenegalOvernight,
	"SenegalFreight":       SenegalFreight,
	"SenegalReturn":        SenegalReturn,
	"SerbiaStandard":       SerbiaStandard,
	"SerbiaExpress":        SerbiaExpress,
	"SerbiaOvernight":      SerbiaOvernight,
	"SerbiaFreight":        SerbiaFreight,
	"SerbiaReturn":         SerbiaReturn,
	"SingaporeStandard":    SingaporeStandard,
	"SingaporeExpress":     SingaporeExpress,
	"SingaporeOvernight":   SingaporeOvernight,
	"SingaporeFreight":     SingaporeFreight,
	"SingaporeReturn":      SingaporeReturn,
	"SlovakiaStandard":     SlovakiaStandard,
	"SlovakiaExpress":      SlovakiaExpress,
	"SlovakiaOvernight":    SlovakiaOvernight,
	"SlovakiaFreight":      SlovakiaFreight,
	"SlovakiaReturn":       SlovakiaReturn,
	"SloveniaStandard":     SloveniaStandard,
	"SloveniaExpress":      SloveniaExpress,
	"SloveniaOvernight":    SloveniaOvernight,
	"SloveniaFreight":      SloveniaFreight,
	"SloveniaReturn":       SloveniaReturn,
	"SpainStandard":        SpainStandard,
	"SpainExpress":         SpainExpress,
	"SpainOvernight":       SpainOvernight,
	"SpainFreight":         SpainFreight,
	"SpainReturn":          SpainReturn,
	"SwedenStandard":       SwedenStandard,
	"SwedenExpress":        SwedenExpress,
	"SwedenOvernight":      SwedenOvernight,
	"SwedenFreight":        SwedenFreight,
	"SwedenReturn":         SwedenReturn,
	"SwitzerlandStandard":  SwitzerlandStandard,
	"SwitzerlandExpress":   SwitzerlandExpress,
	"SwitzerlandOvernight": SwitzerlandOvernight,
	"SwitzerlandFreight":   SwitzerlandFreight,
	"SwitzerlandReturn":    SwitzerlandReturn,
	"TaiwanStandard":       TaiwanStandard,
	"TaiwanExpress":        TaiwanExpress,
	"TaiwanOvernight":      TaiwanOvernight,
	"TaiwanFreight":        TaiwanFreight,
	"TaiwanReturn":         TaiwanReturn,
	"ThailandStandard":     ThailandStandard,
	"ThailandExpress":      ThailandExpress,
	"ThailandOvernight":    ThailandOvernight,
	"ThailandFreight":      ThailandFreight,
	"ThailandReturn":       ThailandReturn,
	"TunisiaStandard":      TunisiaStandard,
	"TunisiaExpress":       TunisiaExpress,
	"TunisiaOvernight":     TunisiaOvernight,
	"TunisiaFreight":       TunisiaFreight,
	"TunisiaReturn":        TunisiaReturn,
	"TurkeyStandard":       TurkeyStandard,
	"TurkeyExpress":        TurkeyExpress,
	"TurkeyOvernight":      TurkeyOvernight,
	"TurkeyFreight":        TurkeyFreight,
	"TurkeyReturn":         TurkeyReturn,
	"UkraineStandard":      UkraineStandard,
	"UkraineExpress":       UkraineExpress,
	"UkraineOvernight":     UkraineOvernight,
	"UkraineFreight":       UkraineFreight,
	"UkraineReturn":        UkraineReturn,
	"UruguayStandard":      UruguayStandard,
	"UruguayExpress":       UruguayExpress,
	"UruguayOvernight":     UruguayOvernight,
	"UruguayFreight":       UruguayFreight,
	"UruguayReturn":        UruguayReturn,
	"VietnamStandard":      VietnamStandard,
	"VietnamExpress":       VietnamExpress,
	"VietnamOvernight":     VietnamOvernight,
	"VietnamFreight":       VietnamFreight,
	"VietnamReturn":        VietnamReturn,
}

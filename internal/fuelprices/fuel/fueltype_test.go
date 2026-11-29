package fuel

import "testing"

func TestParseType(t *testing.T) {
	for in, want := range map[string]Type{
		"diesel": Diesel, "Diesel": Diesel, "DIESEL": Diesel,
		"octane100": Octane100, "Octane100": Octane100,
		"unleaded95": Unleaded95, "": Unleaded95, "petrol": Unleaded95,
	} {
		if got := ParseType(in); got != want {
			t.Errorf("ParseType(%q) = %q, want %q", in, got, want)
		}
	}
}

// The integer mapping is the on-disk encoding of the fueltype column and must
// not drift.
func TestTypeIntRoundTrip(t *testing.T) {
	want := map[Type]int{Unleaded95: 1, Octane100: 2, Diesel: 3}
	for fuelType, i := range want {
		if got := fuelType.Int(); got != i {
			t.Errorf("%q.Int() = %d, want %d", fuelType, got, i)
		}
		got, err := TypeFromInt(i)
		if err != nil {
			t.Fatalf("TypeFromInt(%d): %v", i, err)
		}
		if got != fuelType {
			t.Errorf("TypeFromInt(%d) = %q, want %q", i, got, fuelType)
		}
	}
	if _, err := TypeFromInt(4); err == nil {
		t.Error("TypeFromInt(4) = nil error, want an error")
	}
}

func TestTypeFromOKName(t *testing.T) {
	want := map[string]Type{"Blyfri 95": Unleaded95, "Oktan 100": Octane100, "Svovlfri Diesel": Diesel}
	for name, fuelType := range want {
		if got, ok := typeFromOKName(name); !ok || got != fuelType {
			t.Errorf("typeFromOKName(%q) = %q, %v, want %q", name, got, ok, fuelType)
		}
	}
	if _, ok := typeFromOKName("AdBlue"); ok {
		t.Error("typeFromOKName(\"AdBlue\") matched, want no match")
	}
}

func TestStationPricesTakesMostCommon(t *testing.T) {
	resp := &okStationsResponse{Tankstationer: []okStation{
		{Produkter: []okProduct{{"Blyfri 95", 15.59}, {"Svovlfri Diesel", 17.39}}},
		{Produkter: []okProduct{{"Blyfri 95", 15.59}}},
		{Produkter: []okProduct{{"Blyfri 95", 14.99}, {"AdBlue", 9.99}}},
		{}, // car wash: no products
	}}
	got := stationPrices(resp)
	want := map[Type]float64{Unleaded95: 15.59, Diesel: 17.39}
	if len(got) != len(want) {
		t.Fatalf("stationPrices = %v, want %v", got, want)
	}
	for fuelType, price := range want {
		if got[fuelType] != price {
			t.Errorf("stationPrices[%q] = %v, want %v", fuelType, got[fuelType], price)
		}
	}
}

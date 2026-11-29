package fuel

import (
	"fmt"
	"strings"
)

// Type is a fuel type. Its string form is the name used in the JSON API.
type Type string

const (
	Unleaded95 Type = "Unleaded95"
	Octane100  Type = "Octane100"
	Diesel     Type = "Diesel"
)

// AllTypes is the set of fuel types the job fetches, in fetch order.
var AllTypes = []Type{Diesel, Octane100, Unleaded95}

// ParseType maps a query-string value to a fuel type, defaulting to Unleaded95.
func ParseType(s string) Type {
	switch strings.ToLower(s) {
	case "octane100":
		return Octane100
	case "diesel":
		return Diesel
	default:
		return Unleaded95
	}
}

// Int is the fueltype column value.
func (t Type) Int() int {
	switch t {
	case Unleaded95:
		return 1
	case Octane100:
		return 2
	case Diesel:
		return 3
	}
	return 0
}

// TypeFromInt maps a fueltype column value back to a fuel type.
func TypeFromInt(i int) (Type, error) {
	switch i {
	case 1:
		return Unleaded95, nil
	case 2:
		return Octane100, nil
	case 3:
		return Diesel, nil
	}
	return "", fmt.Errorf("unknown integer fuel type '%d'", i)
}

// typeFromOKName maps a product name in the OK.dk station list to a fuel type.
func typeFromOKName(name string) (Type, bool) {
	switch name {
	case "Blyfri 95":
		return Unleaded95, true
	case "Oktan 100":
		return Octane100, true
	case "Svovlfri Diesel":
		return Diesel, true
	}
	return "", false
}

// Name is the fuel's name as it is sold in each language: OK's own names in
// Danish, and the usual European English pump names.
func (t Type) Name(l Language) string {
	switch t {
	case Octane100:
		if l == Danish {
			return "Oktan 100"
		}
		return "Unleaded 100"
	case Diesel:
		return "Diesel"
	default:
		if l == Danish {
			return "Blyfri 95"
		}
		return "Unleaded 95"
	}
}

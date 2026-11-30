// SPDX-License-Identifier: MPL-2.0

package common

import (
	"math"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// MaxInt32 is the largest number Rustrak stores in its 32-bit integer
// columns, such as IDs and counts.
const MaxInt32 = math.MaxInt32

// IDValidator accepts the IDs Rustrak can hold: 1 to the largest int32. A
// larger value would otherwise wrap around when converted for the API and
// address a different object.
func IDValidator() validator.Int64 {
	return int64validator.Between(1, MaxInt32)
}

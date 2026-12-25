package sms

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"

	"github.com/fkgi/teldata"
)

type addrValue interface {
	Length() int
	String() string
	Bytes() []byte
}

const (
	// TypeUnknown of TON
	TypeUnknown byte = 0
	// TypeInternational of TON
	TypeInternational byte = 1
	// TypeNational of TON
	TypeNational byte = 2
	// TypeNetworkSpecific of TON
	TypeNetworkSpecific byte = 3
	// TypeSubscriber of TON
	TypeSubscriber byte = 4
	// TypeAlphanumeric of TON
	TypeAlphanumeric byte = 5
	// TypeAbbreviated of TON
	TypeAbbreviated byte = 6

	// PlanUnknown of NPI
	PlanUnknown byte = 0
	// PlanISDNTelephone of NPI
	PlanISDNTelephone byte = 1
	// PlanData of NPI
	PlanData byte = 3
	// PlanTelex of NPI
	PlanTelex byte = 4
	// PlanSCSpecific1 of NPI
	PlanSCSpecific1 byte = 5
	// PlanSCSpecific2 of NPI
	PlanSCSpecific2 byte = 6
	// PlanNational of NPI
	PlanNational byte = 8
	// PlanPrivate of NPI
	PlanPrivate byte = 9
	// PlanERMES of NPI
	PlanERMES byte = 10
)

// Address is SMS originator/destination address
type Address struct {
	TON  byte      `json:"ton"`
	NPI  byte      `json:"npi"`
	Addr addrValue `json:"addr"`
}

func (a Address) String() string {
	if a.Addr == nil {
		return fmt.Sprintf("TON/NPI=%d/%d addr=<empty>", a.TON, a.NPI)
	}
	switch v := a.Addr.(type) {
	case teldata.TBCD:
		if a.Addr.Length() > 20 {
			a.Addr = teldata.TBCD(v[:10])
		}
	case GSM7bitString:
		if a.Addr.Length() > 11 {
			a.Addr = v.trim(11)
		}
	}
	return fmt.Sprintf("TON/NPI=%d/%d addr=%s", a.TON, a.NPI, a.Addr)
}

// SetAddr updates address value
func (a *Address) SetAddr(s string) (e error) {
	if len(s) == 0 {
		a.Addr = nil
	} else if a.TON == TypeAlphanumeric {
		a.Addr, e = StringToGSM7bit(s)
	} else {
		a.Addr, e = teldata.ParseTBCD(s)
	}
	return
}

// Clone this address
func (a Address) Clone() (b Address) {
	b.TON = a.TON
	b.NPI = a.NPI
	switch addr := a.Addr.(type) {
	case GSM7bitString:
		tmp := make([]rune, len(addr))
		copy(tmp, addr)
		b.Addr = GSM7bitString(tmp)
	case teldata.TBCD:
		tmp := make([]byte, len(addr))
		copy(tmp, addr)
		b.Addr = teldata.TBCD(tmp)
	default:
		b.Addr = nil
	}
	return
}

// Equal reports a and b are same
func (a Address) Equal(b Address) bool {
	if a.TON != b.TON || a.NPI != b.NPI {
		return false
	}
	if a.Addr == nil && b.Addr == nil {
		return true
	}
	if (a.Addr == nil) != (b.Addr == nil) {
		return false
	}
	var at, bt bool
	switch a.Addr.(type) {
	case GSM7bitString:
		at = true
	default:
		at = false
	}
	switch b.Addr.(type) {
	case GSM7bitString:
		bt = true
	default:
		bt = false
	}
	if at != bt {
		return false
	}
	return a.Addr.String() == b.Addr.String()
}

// UnmarshalJSON provide custom marshaller
func (a *Address) UnmarshalJSON(b []byte) (e error) {
	type alias Address
	al := struct {
		Addr string `json:"addr"`
		*alias
	}{
		alias: (*alias)(a),
	}
	if e = json.Unmarshal(b, &al); e != nil {
		return
	}

	if len(al.Addr) == 0 {
		a.Addr = nil
	} else if a.TON == 0x05 {
		a.Addr, e = StringToGSM7bit(al.Addr)
	} else {
		a.Addr, e = teldata.ParseTBCD(al.Addr)
	}
	return
}

// MarshalJSON provide custom marshaller
func (a Address) MarshalJSON() ([]byte, error) {
	type alias Address
	al := struct {
		*alias
		Addr string `json:"addr"`
	}{
		alias: (*alias)(&a)}
	if a.Addr == nil {
		al.Addr = ""
	} else {
		al.Addr = a.Addr.String()
	}
	return json.Marshal(al)
}

// RegexpMatch check matching text of address
func (a Address) RegexpMatch(re *regexp.Regexp) bool {
	if a.Addr == nil {
		return false
	}
	return re.MatchString(a.Addr.String())
}

// Marshal generate binary data and semi-octet length of this Address
func (a Address) Marshal() (l byte, b []byte) {
	switch v := a.Addr.(type) {
	case teldata.TBCD:
		if a.Addr.Length() > 20 {
			a.Addr = teldata.TBCD(v[:10])
		}
		l = byte(a.Addr.Length())
		if a.TON == TypeAlphanumeric {
			a.TON = TypeUnknown
		}
	case GSM7bitString:
		if a.Addr.Length() > 11 {
			a.Addr = v.trim(11)
		}
		l = byte(a.Addr.Length() * 7 / 4)
		if a.Addr.Length()*7%4 != 0 {
			l++
		}
		a.TON = TypeAlphanumeric
		a.NPI = PlanUnknown
	default:
		// null addr
	}

	b = []byte{0x80}
	b[0] |= (a.TON & 0x07) << 4
	b[0] |= a.NPI & 0x0f

	if a.Addr != nil {
		b = append(b, a.Addr.Bytes()...)
	}
	return
}

// UnmarshalAddress make Address from binary data and semi-octet length
func UnmarshalAddress(l byte, b []byte) (a Address) {
	a.TON = (b[0] >> 4) & 0x07
	a.NPI = b[0] & 0x0f

	b = b[1:]
	if a.TON == TypeAlphanumeric {
		l = l * 4 / 7
		a.Addr = UnmarshalGSM7bitString(0, int(l), b)
	} else {
		if l%2 == 1 {
			b[len(b)-1] |= 0xf0
		}
		a.Addr = teldata.TBCD(b)
	}
	return
}

func readTPAddr(r *bytes.Reader) (a Address, e error) {
	var l byte
	if l, e = r.ReadByte(); e != nil {
		return
	}
	if l > 20 {
		e = ErrInvalidLength
		return
	}

	b := make([]byte, l/2+l%2+1)
	var i int
	if i, e = r.Read(b); e == nil {
		if i != len(b) {
			e = io.EOF
		} else {
			a = UnmarshalAddress(l, b)
		}
	}
	return
}

func readRPAddr(r *bytes.Reader) (a Address, e error) {
	var l byte
	if l, e = r.ReadByte(); e != nil {
		return
	}
	if l == 0 {
		return
	}
	if l == 1 || l > 11 {
		e = ErrInvalidLength
		return
	}

	b := make([]byte, l)
	var i int
	if i, e = r.Read(b); e == nil {
		if i != len(b) {
			e = io.EOF
		} else if (b[0]>>4)&0x07 == TypeAlphanumeric {
			e = errors.New("unexpected type of number")
		} else {
			a = UnmarshalAddress((l-1)*2, b)
		}
	}
	return
}

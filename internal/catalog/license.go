package catalog

import "errors"

// License contains only non-secret fields of an independently verified
// account license. The protected licensecache is not a supported input.
type License struct {
	PackageID, OwnerID       uint32
	Flags, Type              uint32
	MinuteLimit, MinutesUsed int32
}

var ErrIncomplete = errors.New("account licenses or package mappings incomplete")

// LicensedApps joins direct account licenses with package contents, regardless
// of install or play history. A missing ID is never evidence of non-ownership.
func LicensedApps(account uint32, licenses []License, packages map[uint32]Package, now int64) (map[uint32]bool, error) {
	if account == 0 || licenses == nil || now <= 0 {
		return nil, ErrIncomplete
	}
	apps := make(map[uint32]bool)
	var err error
	for _, l := range licenses {
		if l.PackageID == 0 || (l.OwnerID != 0 && l.OwnerID != account) {
			continue
		}
		// Pending, expired, cancelled, not activated, refund or borrowed.
		// RegionRestrictionExpired (0x200) does not expire the license.
		const inactive = 0x02 | 0x04 | 0x08 | 0x10 | 0x20 | 0x400 | 0x800 | 0x2000 | 0x4000 | 0x40000
		const allowed = 0x01 | 0x40 | 0x80 | 0x100 | 0x200 | 0x8000 | 0x80000 | 0x100000
		if l.Flags&inactive != 0 {
			continue
		}
		p, ok := packages[l.PackageID]
		if !ok || l.OwnerID == 0 || l.Type == 0 || l.Type > 7 || l.Flags&^allowed != 0 ||
			l.MinuteLimit < 0 || l.MinutesUsed < 0 {
			err = ErrIncomplete
			continue
		}
		if l.MinuteLimit > 0 && l.MinutesUsed >= l.MinuteLimit {
			continue
		}
		if int64(p.Start) > now || (p.Expiry != 0 && int64(p.Expiry) <= now) {
			continue
		}
		for _, id := range p.Apps {
			apps[id] = true
		}
	}
	return apps, err
}

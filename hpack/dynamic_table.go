package hpack

type DynamicTable struct {
	headers []HeaderField
	size    uint32 //current size of dynamic table
	maxSize uint32 //max size of dynamic table
}

// create new dynamic table based on given max size
func NewDynamicTable(maxSize uint32) *DynamicTable {
	return &DynamicTable{maxSize: maxSize}
}

// returns headerfield at given index
func (d *DynamicTable) At(i int) (HeaderField, bool) {
	if i < 0 || i >= len(d.headers) {
		return HeaderField{}, false
	}

	return d.headers[i], true
}

// adds headerfiled to start of dynamic table,
// header is bigger than table max size emtpy table and return
// if not insert it at first in table: if it can't fit into table because of older entries
// remove entreis from end of table one by one until it fit
func (d *DynamicTable) Add(h HeaderField) {
	//cal size of user entry
	size := uint32(len(h.Name) + len(h.Value) + 32)

	// entry can never fit: table becomes empty, entry is not stored
	if size > d.maxSize {
		d.headers = nil
		d.size = 0
		return
	}

	// loop until entry can fit into table and also cut loop when table is empty
	for d.size+size > d.maxSize && len(d.headers) > 0 {
		//removing last headerfield entry and updating size of table
		last := d.headers[len(d.headers)-1]
		d.size -= uint32(len(last.Name) + len(last.Value) + 32)
		d.headers = d.headers[:len(d.headers)-1]
	}
	//append entry at start adn updating size of table
	d.headers = append([]HeaderField{h}, d.headers...)
	d.size += size
}

// resize the dynamic based on given size,
// if given size is lower than size before removing entries(last ones first)
func (d *DynamicTable) SetMaxSize(size uint32) {
	d.maxSize = size
	//loop until table size is greater than given max size and table is empty
	for d.size > d.maxSize && len(d.headers) > 0 {
		//remove last headerfile on table
		last := d.headers[len(d.headers)-1]
		d.size -= uint32(len(last.Name) + len(last.Value) + 32)
		d.headers = d.headers[:len(d.headers)-1]
	}
}

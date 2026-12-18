package parquet

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"sync"

	pq "github.com/parquet-go/parquet-go"
	"github.com/parquet-go/parquet-go/encoding"

	"lazyoption/internal/marketdata"
)

const maxPooledParquetFileBytes = 16 << 20 // 16 MiB

var parquetFileBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 0, 1<<20)
		return &b
	},
}

var _ marketdata.CompactOptionQuoteReader = (*Store)(nil)

// ReadOptionExpirationCompact decodes an option expiration Parquet partition directly
// via parquet-go's columnar page APIs into a pointer-free CompactOptionQuote slice
// paired with a deduplicated contract metadata table, skipping unused columns
// (ts_event_ns, side, flags) and avoiding per-row reflection and string allocations.
func (s *Store) ReadOptionExpirationCompact(symbol, date, expiration string, dst *marketdata.CompactOptionExpirationData) (bool, error) {
	if dst == nil {
		return false, fmt.Errorf("compact destination is nil")
	}
	dst.Contracts = dst.Contracts[:0]
	dst.Quotes = dst.Quotes[:0]
	dst.Sorted = true

	p := s.optionExpirationPath(symbol, date, expiration)
	f, err := os.Open(p)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("open parquet %s: %w", p, err)
	}

	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return false, fmt.Errorf("stat parquet %s: %w", p, err)
	}
	if info.IsDir() {
		_ = f.Close()
		return false, nil
	}
	size := info.Size()
	if size == 0 {
		_ = f.Close()
		return true, nil
	}

	var readerAt io.ReaderAt
	if size <= maxPooledParquetFileBytes {
		bp := parquetFileBufPool.Get().(*[]byte)
		buf := *bp
		if int64(cap(buf)) < size {
			buf = make([]byte, size)
		} else {
			buf = buf[:size]
		}
		_, rErr := io.ReadFull(f, buf)
		_ = f.Close()
		if rErr != nil {
			if cap(buf) <= maxPooledParquetFileBytes {
				*bp = buf[:0]
				parquetFileBufPool.Put(bp)
			}
			return false, fmt.Errorf("read parquet %s: %w", p, rErr)
		}
		defer func() {
			if cap(buf) <= maxPooledParquetFileBytes {
				*bp = buf[:0]
				parquetFileBufPool.Put(bp)
			}
		}()
		readerAt = bytes.NewReader(buf)
	} else {
		defer f.Close()
		readerAt = f
	}

	file, err := pq.OpenFile(readerAt, size, pq.SkipPageIndex(true), pq.SkipBloomFilters(true))
	if err != nil {
		return false, fmt.Errorf("open parquet file %s: %w", p, err)
	}

	totalRows := int(file.NumRows())
	if totalRows == 0 {
		return true, nil
	}

	if cap(dst.Quotes) >= totalRows {
		dst.Quotes = dst.Quotes[:totalRows]
	} else {
		dst.Quotes = make([]marketdata.CompactOptionQuote, totalRows)
	}

	colTsRecv := -1
	colRawSym := -1
	colOptType := -1
	colStrike := -1
	colBid := -1
	colAsk := -1
	colBidSize := -1
	colAskSize := -1
	colLast := -1
	colLastSize := -1

	for idx, path := range file.Schema().Columns() {
		if len(path) != 1 {
			continue
		}
		switch path[0] {
		case "ts_recv_ns":
			colTsRecv = idx
		case "raw_symbol":
			colRawSym = idx
		case "option_type":
			colOptType = idx
		case "strike":
			colStrike = idx
		case "bid":
			colBid = idx
		case "ask":
			colAsk = idx
		case "bid_size":
			colBidSize = idx
		case "ask_size":
			colAskSize = idx
		case "last":
			colLast = idx
		case "last_size":
			colLastSize = idx
		}
	}

	// If any compact quote field is missing from the file schema, clear dst.Quotes
	// so a reused pooled slice never leaks stale values.
	if colTsRecv < 0 || colRawSym < 0 || colBid < 0 || colAsk < 0 || colLast < 0 ||
		colBidSize < 0 || colAskSize < 0 || colLastSize < 0 {
		clear(dst.Quotes)
	}

	symToID := make(map[string]uint32, 256)
	contracts := dst.Contracts[:0]
	var hasType []bool
	var hasStrike []bool
	remType := 0
	remStrike := 0

	sorted := true
	var prevTs int64
	hasPrevTs := false
	baseRow := 0

	for _, rg := range file.RowGroups() {
		rgRows := int(rg.NumRows())
		if rgRows <= 0 {
			continue
		}
		if baseRow+rgRows > len(dst.Quotes) {
			rgRows = len(dst.Quotes) - baseRow
			if rgRows <= 0 {
				break
			}
		}
		chunks := rg.ColumnChunks()
		slice := dst.Quotes[baseRow : baseRow+rgRows]

		if colTsRecv >= 0 && colTsRecv < len(chunks) {
			if err := readTsRecvColumn(chunks[colTsRecv], slice, &sorted, &prevTs, &hasPrevTs); err != nil {
				return false, fmt.Errorf("read ts_recv_ns in %s: %w", p, err)
			}
		}

		prevContracts := len(contracts)
		if colRawSym >= 0 && colRawSym < len(chunks) {
			var rErr error
			contracts, rErr = readRawSymbolColumn(chunks[colRawSym], slice, symToID, contracts)
			if rErr != nil {
				return false, fmt.Errorf("read raw_symbol in %s: %w", p, rErr)
			}
		}
		if newCnt := len(contracts) - prevContracts; newCnt > 0 {
			hasType = append(hasType, make([]bool, newCnt)...)
			hasStrike = append(hasStrike, make([]bool, newCnt)...)
			remType += newCnt
			remStrike += newCnt
		}

		if colOptType >= 0 && colOptType < len(chunks) && remType > 0 {
			if err := readOptionTypeColumn(chunks[colOptType], slice, contracts, hasType, &remType); err != nil {
				return false, fmt.Errorf("read option_type in %s: %w", p, err)
			}
		}

		if colStrike >= 0 && colStrike < len(chunks) && remStrike > 0 {
			if err := readStrikeColumn(chunks[colStrike], slice, contracts, hasStrike, &remStrike); err != nil {
				return false, fmt.Errorf("read strike in %s: %w", p, err)
			}
		}

		if colBid >= 0 && colBid < len(chunks) {
			if err := readFloat64Column(chunks[colBid], slice, quoteFieldBid); err != nil {
				return false, fmt.Errorf("read bid in %s: %w", p, err)
			}
		}
		if colAsk >= 0 && colAsk < len(chunks) {
			if err := readFloat64Column(chunks[colAsk], slice, quoteFieldAsk); err != nil {
				return false, fmt.Errorf("read ask in %s: %w", p, err)
			}
		}
		if colLast >= 0 && colLast < len(chunks) {
			if err := readFloat64Column(chunks[colLast], slice, quoteFieldLast); err != nil {
				return false, fmt.Errorf("read last in %s: %w", p, err)
			}
		}

		if colBidSize >= 0 && colBidSize < len(chunks) {
			if err := readUint32Column(chunks[colBidSize], slice, quoteFieldBidSize); err != nil {
				return false, fmt.Errorf("read bid_size in %s: %w", p, err)
			}
		}
		if colAskSize >= 0 && colAskSize < len(chunks) {
			if err := readUint32Column(chunks[colAskSize], slice, quoteFieldAskSize); err != nil {
				return false, fmt.Errorf("read ask_size in %s: %w", p, err)
			}
		}
		if colLastSize >= 0 && colLastSize < len(chunks) {
			if err := readUint32Column(chunks[colLastSize], slice, quoteFieldLastSize); err != nil {
				return false, fmt.Errorf("read last_size in %s: %w", p, err)
			}
		}

		baseRow += rgRows
	}

	dst.Contracts = contracts
	dst.Quotes = dst.Quotes[:baseRow]
	dst.Sorted = sorted
	return true, nil
}

type quoteFloatField uint8

const (
	quoteFieldBid quoteFloatField = iota
	quoteFieldAsk
	quoteFieldLast
)

type quoteUint32Field uint8

const (
	quoteFieldBidSize quoteUint32Field = iota
	quoteFieldAskSize
	quoteFieldLastSize
)

func internOptionType(b []byte) string {
	switch string(b) {
	case "call":
		return "call"
	case "put":
		return "put"
	default:
		return string(b)
	}
}

func internContractSymbol(b []byte, symToID map[string]uint32, contracts []marketdata.CompactOptionContract) (uint32, []marketdata.CompactOptionContract) {
	if id, ok := symToID[string(b)]; ok {
		return id, contracts
	}
	s := string(b)
	id := uint32(len(contracts))
	symToID[s] = id
	contracts = append(contracts, marketdata.CompactOptionContract{RawSymbol: s})
	return id, contracts
}

func readTsRecvColumn(chunk pq.ColumnChunk, dst []marketdata.CompactOptionQuote, sorted *bool, prevTs *int64, hasPrevTs *bool) error {
	pages := chunk.Pages()
	defer pages.Close()

	pos := 0
	var valBuf []pq.Value
	for pos < len(dst) {
		page, err := pages.ReadPage()
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}

		n := int(page.NumValues())
		if n > len(dst)-pos {
			n = len(dst) - pos
		}

		if page.DefinitionLevels() == nil && page.RepetitionLevels() == nil {
			data := page.Data()
			if dict := page.Dictionary(); dict != nil && data.Kind() == encoding.Int32 {
				dictData := dict.Page().Data()
				if dictData.Kind() == encoding.Int64 {
					dictVals := dictData.Int64()
					idxs := data.Int32()[:n]
					for i, idx := range idxs {
						ts := dictVals[idx]
						if *hasPrevTs && ts < *prevTs {
							*sorted = false
						}
						*prevTs = ts
						*hasPrevTs = true
						dst[pos+i].TsRecvNs = ts
					}
					pos += n
					pq.Release(page)
					continue
				}
			} else if dict == nil && data.Kind() == encoding.Int64 {
				vals := data.Int64()[:n]
				for i, ts := range vals {
					if *hasPrevTs && ts < *prevTs {
						*sorted = false
					}
					*prevTs = ts
					*hasPrevTs = true
					dst[pos+i].TsRecvNs = ts
				}
				pos += n
				pq.Release(page)
				continue
			}
		}

		// Fallback for optional/nullable or non-standard encodings.
		if len(valBuf) == 0 {
			valBuf = make([]pq.Value, 1024)
		}
		vr := page.Values()
		for pos < len(dst) {
			readN, rErr := vr.ReadValues(valBuf)
			for i := 0; i < readN && pos < len(dst); i++ {
				var ts int64
				if !valBuf[i].IsNull() {
					ts = valBuf[i].Int64()
				}
				if *hasPrevTs && ts < *prevTs {
					*sorted = false
				}
				*prevTs = ts
				*hasPrevTs = true
				dst[pos].TsRecvNs = ts
				pos++
			}
			if rErr != nil {
				if rErr == io.EOF {
					break
				}
				pq.Release(page)
				return rErr
			}
		}
		pq.Release(page)
	}
	return nil
}

func readRawSymbolColumn(
	chunk pq.ColumnChunk,
	dst []marketdata.CompactOptionQuote,
	symToID map[string]uint32,
	contracts []marketdata.CompactOptionContract,
) ([]marketdata.CompactOptionContract, error) {
	pages := chunk.Pages()
	defer pages.Close()

	pos := 0
	var lastDict pq.Dictionary
	var dictToCID []uint32
	var valBuf []pq.Value

	for pos < len(dst) {
		page, err := pages.ReadPage()
		if err != nil {
			if err == io.EOF {
				break
			}
			return contracts, err
		}

		n := int(page.NumValues())
		if n > len(dst)-pos {
			n = len(dst) - pos
		}

		if page.DefinitionLevels() == nil && page.RepetitionLevels() == nil {
			data := page.Data()
			if dict := page.Dictionary(); dict != nil && data.Kind() == encoding.Int32 {
				if dict != lastDict {
					dLen := dict.Len()
					if cap(dictToCID) >= dLen {
						dictToCID = dictToCID[:dLen]
					} else {
						dictToCID = make([]uint32, dLen)
					}
					dictData := dict.Page().Data()
					if dictData.Kind() == encoding.ByteArray {
						dBytes, dOffs := dictData.ByteArray()
						for j := 0; j < dLen; j++ {
							var cid uint32
							cid, contracts = internContractSymbol(dBytes[dOffs[j]:dOffs[j+1]], symToID, contracts)
							dictToCID[j] = cid
						}
					} else {
						for j := 0; j < dLen; j++ {
							var cid uint32
							cid, contracts = internContractSymbol(dict.Index(int32(j)).ByteArray(), symToID, contracts)
							dictToCID[j] = cid
						}
					}
					lastDict = dict
				}
				idxs := data.Int32()[:n]
				for i, idx := range idxs {
					dst[pos+i].ContractID = dictToCID[idx]
				}
				pos += n
				pq.Release(page)
				continue
			} else if dict == nil && data.Kind() == encoding.ByteArray {
				rawBytes, offs := data.ByteArray()
				for i := 0; i < n; i++ {
					var cid uint32
					cid, contracts = internContractSymbol(rawBytes[offs[i]:offs[i+1]], symToID, contracts)
					dst[pos+i].ContractID = cid
				}
				pos += n
				pq.Release(page)
				continue
			}
		}

		if len(valBuf) == 0 {
			valBuf = make([]pq.Value, 1024)
		}
		vr := page.Values()
		for pos < len(dst) {
			readN, rErr := vr.ReadValues(valBuf)
			for i := 0; i < readN && pos < len(dst); i++ {
				var b []byte
				if !valBuf[i].IsNull() {
					b = valBuf[i].ByteArray()
				}
				var cid uint32
				cid, contracts = internContractSymbol(b, symToID, contracts)
				dst[pos].ContractID = cid
				pos++
			}
			if rErr != nil {
				if rErr == io.EOF {
					break
				}
				pq.Release(page)
				return contracts, rErr
			}
		}
		pq.Release(page)
	}
	return contracts, nil
}

func readOptionTypeColumn(
	chunk pq.ColumnChunk,
	dst []marketdata.CompactOptionQuote,
	contracts []marketdata.CompactOptionContract,
	hasType []bool,
	remType *int,
) error {
	pages := chunk.Pages()
	defer pages.Close()

	pos := 0
	var lastDict pq.Dictionary
	var dictTypes []string
	var valBuf []pq.Value

	for pos < len(dst) && *remType > 0 {
		page, err := pages.ReadPage()
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}

		n := int(page.NumValues())
		if n > len(dst)-pos {
			n = len(dst) - pos
		}

		if page.DefinitionLevels() == nil && page.RepetitionLevels() == nil {
			data := page.Data()
			if dict := page.Dictionary(); dict != nil && data.Kind() == encoding.Int32 {
				if dict != lastDict {
					dLen := dict.Len()
					if cap(dictTypes) >= dLen {
						dictTypes = dictTypes[:dLen]
					} else {
						dictTypes = make([]string, dLen)
					}
					dictData := dict.Page().Data()
					if dictData.Kind() == encoding.ByteArray {
						dBytes, dOffs := dictData.ByteArray()
						for j := 0; j < dLen; j++ {
							dictTypes[j] = internOptionType(dBytes[dOffs[j]:dOffs[j+1]])
						}
					} else {
						for j := 0; j < dLen; j++ {
							dictTypes[j] = internOptionType(dict.Index(int32(j)).ByteArray())
						}
					}
					lastDict = dict
				}
				idxs := data.Int32()[:n]
				for i, idx := range idxs {
					cid := dst[pos+i].ContractID
					if !hasType[cid] {
						contracts[cid].OptionType = dictTypes[idx]
						hasType[cid] = true
						*remType--
						if *remType == 0 {
							break
						}
					}
				}
				pos += n
				pq.Release(page)
				continue
			} else if dict == nil && data.Kind() == encoding.ByteArray {
				rawBytes, offs := data.ByteArray()
				for i := 0; i < n; i++ {
					cid := dst[pos+i].ContractID
					if !hasType[cid] {
						contracts[cid].OptionType = internOptionType(rawBytes[offs[i]:offs[i+1]])
						hasType[cid] = true
						*remType--
						if *remType == 0 {
							break
						}
					}
				}
				pos += n
				pq.Release(page)
				continue
			}
		}

		if len(valBuf) == 0 {
			valBuf = make([]pq.Value, 1024)
		}
		vr := page.Values()
		for pos < len(dst) && *remType > 0 {
			readN, rErr := vr.ReadValues(valBuf)
			for i := 0; i < readN && pos < len(dst); i++ {
				cid := dst[pos].ContractID
				if !hasType[cid] {
					if !valBuf[i].IsNull() {
						contracts[cid].OptionType = internOptionType(valBuf[i].ByteArray())
					}
					hasType[cid] = true
					*remType--
					if *remType == 0 {
						break
					}
				}
				pos++
			}
			if rErr != nil {
				if rErr == io.EOF {
					break
				}
				pq.Release(page)
				return rErr
			}
		}
		pq.Release(page)
	}
	return nil
}

func readStrikeColumn(
	chunk pq.ColumnChunk,
	dst []marketdata.CompactOptionQuote,
	contracts []marketdata.CompactOptionContract,
	hasStrike []bool,
	remStrike *int,
) error {
	pages := chunk.Pages()
	defer pages.Close()

	pos := 0
	var valBuf []pq.Value

	for pos < len(dst) && *remStrike > 0 {
		page, err := pages.ReadPage()
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}

		n := int(page.NumValues())
		if n > len(dst)-pos {
			n = len(dst) - pos
		}

		if page.DefinitionLevels() == nil && page.RepetitionLevels() == nil {
			data := page.Data()
			if dict := page.Dictionary(); dict != nil && data.Kind() == encoding.Int32 {
				dictData := dict.Page().Data()
				if dictData.Kind() == encoding.Double {
					dictVals := dictData.Double()
					idxs := data.Int32()[:n]
					for i, idx := range idxs {
						cid := dst[pos+i].ContractID
						if !hasStrike[cid] {
							contracts[cid].Strike = dictVals[idx]
							hasStrike[cid] = true
							*remStrike--
							if *remStrike == 0 {
								break
							}
						}
					}
					pos += n
					pq.Release(page)
					continue
				}
			} else if dict == nil && data.Kind() == encoding.Double {
				vals := data.Double()[:n]
				for i, strike := range vals {
					cid := dst[pos+i].ContractID
					if !hasStrike[cid] {
						contracts[cid].Strike = strike
						hasStrike[cid] = true
						*remStrike--
						if *remStrike == 0 {
							break
						}
					}
				}
				pos += n
				pq.Release(page)
				continue
			}
		}

		if len(valBuf) == 0 {
			valBuf = make([]pq.Value, 1024)
		}
		vr := page.Values()
		for pos < len(dst) && *remStrike > 0 {
			readN, rErr := vr.ReadValues(valBuf)
			for i := 0; i < readN && pos < len(dst); i++ {
				cid := dst[pos].ContractID
				if !hasStrike[cid] {
					if !valBuf[i].IsNull() {
						contracts[cid].Strike = valBuf[i].Double()
					}
					hasStrike[cid] = true
					*remStrike--
					if *remStrike == 0 {
						break
					}
				}
				pos++
			}
			if rErr != nil {
				if rErr == io.EOF {
					break
				}
				pq.Release(page)
				return rErr
			}
		}
		pq.Release(page)
	}
	return nil
}

func readFloat64Column(
	chunk pq.ColumnChunk,
	dst []marketdata.CompactOptionQuote,
	field quoteFloatField,
) error {
	pages := chunk.Pages()
	defer pages.Close()

	pos := 0
	var valBuf []pq.Value
	for pos < len(dst) {
		page, err := pages.ReadPage()
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}

		n := int(page.NumValues())
		if n > len(dst)-pos {
			n = len(dst) - pos
		}

		if page.DefinitionLevels() == nil && page.RepetitionLevels() == nil {
			data := page.Data()
			if dict := page.Dictionary(); dict != nil && data.Kind() == encoding.Int32 {
				dictData := dict.Page().Data()
				if dictData.Kind() == encoding.Double {
					dictVals := dictData.Double()
					idxs := data.Int32()[:n]
					target := dst[pos : pos+n]
					switch field {
					case quoteFieldBid:
						for i, idx := range idxs {
							target[i].Bid = dictVals[idx]
						}
					case quoteFieldAsk:
						for i, idx := range idxs {
							target[i].Ask = dictVals[idx]
						}
					case quoteFieldLast:
						for i, idx := range idxs {
							target[i].Last = dictVals[idx]
						}
					}
					pos += n
					pq.Release(page)
					continue
				}
			} else if dict == nil && data.Kind() == encoding.Double {
				vals := data.Double()[:n]
				target := dst[pos : pos+n]
				switch field {
				case quoteFieldBid:
					for i, v := range vals {
						target[i].Bid = v
					}
				case quoteFieldAsk:
					for i, v := range vals {
						target[i].Ask = v
					}
				case quoteFieldLast:
					for i, v := range vals {
						target[i].Last = v
					}
				}
				pos += n
				pq.Release(page)
				continue
			}
		}

		if len(valBuf) == 0 {
			valBuf = make([]pq.Value, 1024)
		}
		vr := page.Values()
		for pos < len(dst) {
			readN, rErr := vr.ReadValues(valBuf)
			switch field {
			case quoteFieldBid:
				for i := 0; i < readN && pos < len(dst); i++ {
					if !valBuf[i].IsNull() {
						dst[pos].Bid = valBuf[i].Double()
					}
					pos++
				}
			case quoteFieldAsk:
				for i := 0; i < readN && pos < len(dst); i++ {
					if !valBuf[i].IsNull() {
						dst[pos].Ask = valBuf[i].Double()
					}
					pos++
				}
			case quoteFieldLast:
				for i := 0; i < readN && pos < len(dst); i++ {
					if !valBuf[i].IsNull() {
						dst[pos].Last = valBuf[i].Double()
					}
					pos++
				}
			}
			if rErr != nil {
				if rErr == io.EOF {
					break
				}
				pq.Release(page)
				return rErr
			}
		}
		pq.Release(page)
	}
	return nil
}

func readUint32Column(
	chunk pq.ColumnChunk,
	dst []marketdata.CompactOptionQuote,
	field quoteUint32Field,
) error {
	pages := chunk.Pages()
	defer pages.Close()

	pos := 0
	var valBuf []pq.Value
	for pos < len(dst) {
		page, err := pages.ReadPage()
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}

		n := int(page.NumValues())
		if n > len(dst)-pos {
			n = len(dst) - pos
		}

		if page.DefinitionLevels() == nil && page.RepetitionLevels() == nil {
			data := page.Data()
			if dict := page.Dictionary(); dict != nil && data.Kind() == encoding.Int32 {
				dictData := dict.Page().Data()
				if dictData.Kind() == encoding.Int32 {
					dictVals := dictData.Uint32()
					idxs := data.Int32()[:n]
					target := dst[pos : pos+n]
					switch field {
					case quoteFieldBidSize:
						for i, idx := range idxs {
							target[i].BidSize = dictVals[idx]
						}
					case quoteFieldAskSize:
						for i, idx := range idxs {
							target[i].AskSize = dictVals[idx]
						}
					case quoteFieldLastSize:
						for i, idx := range idxs {
							target[i].LastSize = dictVals[idx]
						}
					}
					pos += n
					pq.Release(page)
					continue
				}
			} else if dict == nil && data.Kind() == encoding.Int32 {
				vals := data.Uint32()[:n]
				target := dst[pos : pos+n]
				switch field {
				case quoteFieldBidSize:
					for i, v := range vals {
						target[i].BidSize = v
					}
				case quoteFieldAskSize:
					for i, v := range vals {
						target[i].AskSize = v
					}
				case quoteFieldLastSize:
					for i, v := range vals {
						target[i].LastSize = v
					}
				}
				pos += n
				pq.Release(page)
				continue
			}
		}

		if len(valBuf) == 0 {
			valBuf = make([]pq.Value, 1024)
		}
		vr := page.Values()
		for pos < len(dst) {
			readN, rErr := vr.ReadValues(valBuf)
			switch field {
			case quoteFieldBidSize:
				for i := 0; i < readN && pos < len(dst); i++ {
					if !valBuf[i].IsNull() {
						dst[pos].BidSize = valBuf[i].Uint32()
					}
					pos++
				}
			case quoteFieldAskSize:
				for i := 0; i < readN && pos < len(dst); i++ {
					if !valBuf[i].IsNull() {
						dst[pos].AskSize = valBuf[i].Uint32()
					}
					pos++
				}
			case quoteFieldLastSize:
				for i := 0; i < readN && pos < len(dst); i++ {
					if !valBuf[i].IsNull() {
						dst[pos].LastSize = valBuf[i].Uint32()
					}
					pos++
				}
			}
			if rErr != nil {
				if rErr == io.EOF {
					break
				}
				pq.Release(page)
				return rErr
			}
		}
		pq.Release(page)
	}
	return nil
}

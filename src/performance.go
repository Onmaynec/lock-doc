package main

import (
	"fmt"
	"io"
	"os"
)

const diagnosticBufferSize = 128 << 10

// Reuse a bounded buffer, while requiring exactly the declared resource size.
// CopyBuffer alone returns nil on a short read at EOF.
func copyResource(w io.Writer, f io.ReaderAt, start,length int64, buf []byte) error {
	if start < 0 || length < 0 || len(buf)==0 {
		return fmt.Errorf("некорректный диапазон чтения")
	}
	n,err:=io.CopyBuffer(w,io.NewSectionReader(f,start,length),buf)
	if err != nil { return err }
	if n != length { return io.ErrUnexpectedEOF }
	return nil
}

// Deep conflict analysis discards preload byte slices in the inventory.
// Re-read those bytes only for actual overlaps. CRC32 still covers preload
// and payload together. Metadata from a changing index is not authoritative.
func writeResourcePreload(w io.Writer,p string,e Entry,buf []byte) error {
	if len(e.Preload)>0 {
		_,err:=w.Write(e.Preload)
		return err
	}
	if e.PreloadLength==0 { return nil }
	n:=int64(e.PreloadLength)
	if n<0 || n>65535 || e.PreloadOffset<0 || e.DataStart<n || e.PreloadOffset>e.DataStart-n {
		return fmt.Errorf("preload вне границ индекса VPK")
	}
	if !regular(p) { return fmt.Errorf("индекс VPK отсутствует или недоступен") }
	f,err:=os.Open(p)
	if err!=nil { return err }
	defer f.Close()
	st,err:=f.Stat()
	if err!=nil { return err }
	if e.PreloadOffset+n>st.Size() { return io.ErrUnexpectedEOF }
	return copyResource(w,f,e.PreloadOffset,n,buf)
}

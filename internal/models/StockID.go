package models

func (t Tool) StockID() uint      { return t.ID }
func (p Ppe) StockID() uint       { return p.ID }
func (m Machinery) StockID() uint { return m.ID }

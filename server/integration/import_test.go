package integration

import (
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestFiles(t *testing.T) {
	f := Files{}
	msgs, err := f.Conversation([]byte("[23/12/2026, 15:00:12] Rosa: agreed 10%\nplus parts\n12/23/26, 3:05 PM - Maria: invoice.jpg (file attached)"))
	if err != nil || len(msgs) != 2 || msgs[0].Text != "agreed 10%\nplus parts" || msgs[1].Attachment != "invoice.jpg" {
		t.Fatal(msgs, err)
	}
	book := excelize.NewFile()
	defer book.Close()
	for cell, row := range map[string][]string{"A1": {"date", "amount", "reference", "currency", "counterparty"}, "A2": {"12/05/2025", "-12.50", "  stmt  12", "usd", "sink"}} {
		if err := book.SetSheetRow("Sheet1", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	data, err := book.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	rows, err := f.Statement("book.xlsx", data.Bytes())
	if err != nil || len(rows) != 1 || rows[0].Reference != "STMT 12" || rows[0].Date != "2025-05-12" || rows[0].Amount != -1250 {
		t.Fatal(rows, err)
	}
	for _, value := range []string{"1e2", "-0.123", "1,200", "NaN"} {
		if _, err := Money(value); err == nil {
			t.Fatal(value)
		}
	}
}

func TestTransactionDirection(t *testing.T) {
	for kind, wrong := range map[string]int64{"expense": 1, "reimbursement": 1, "distribution": 1, "contribution": -1, "income": -1} {
		row := Transaction{Kind: kind, Date: "2025-04-01", Currency: "DOP", Reference: "R", Counterparty: "Vendor", Amount: wrong}
		if row.Validate() == nil {
			t.Errorf("%s accepted %d", kind, wrong)
		}
		row.Amount = -wrong
		if err := row.Validate(); err != nil {
			t.Error(kind, err)
		}
	}
}

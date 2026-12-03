package postgres

import "fmt"

func addCheck(table, name, expr string) string {
	return fmt.Sprintf(`DO $$ BEGIN
		IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = '%s') THEN
			ALTER TABLE %s ADD CONSTRAINT %s CHECK (%s);
		END IF;
	END $$`, name, table, name, expr)
}

func financeStatements() []string {
	return []string{
		addCheck("platform_fee_settings", "chk_fee_percentage",
			"fee_percentage >= 0 AND fee_percentage <= 100"),
		addCheck("sale_financials", "chk_sale_amounts",
			"gross_amount >= 0 AND platform_fee_amount >= 0 AND organizer_net_amount >= 0 AND gross_amount = platform_fee_amount + organizer_net_amount"),
		addCheck("financial_transactions", "chk_ledger_amount", "amount > 0"),
		addCheck("financial_transactions", "chk_ledger_entry_type",
			"entry_type IN ('SALE_CREDIT','PAYOUT_DEBIT','REFUND_DEBIT','ADJUSTMENT_CREDIT','ADJUSTMENT_DEBIT')"),
		addCheck("payout_requests", "chk_payout_amount", "requested_amount > 0"),
		addCheck("payout_transactions", "chk_payout_tx_amount", "amount > 0"),

		`CREATE UNIQUE INDEX IF NOT EXISTS uq_payout_requests_idempotency
			ON payout_requests (organizer_id, idempotency_key)
			WHERE idempotency_key IS NOT NULL`,

		// Second guard: a payout can be debited only once.
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_ledger_payout_debit
			ON financial_transactions (payout_request_id)
			WHERE entry_type = 'PAYOUT_DEBIT'`,

		`CREATE UNIQUE INDEX IF NOT EXISTS uq_payout_accounts_default
			ON payout_accounts (organizer_id) WHERE is_default AND is_active`,

		`CREATE OR REPLACE FUNCTION forbid_ledger_change() RETURNS trigger AS $$
		BEGIN
			RAISE EXCEPTION 'financial_transactions is append-only';
		END
		$$ LANGUAGE plpgsql`,

		`DO $$ BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgname = 'trg_ledger_append_only') THEN
				CREATE TRIGGER trg_ledger_append_only
				BEFORE UPDATE OR DELETE ON financial_transactions
				FOR EACH ROW EXECUTE FUNCTION forbid_ledger_change();
			END IF;
		END $$`,
	}
}

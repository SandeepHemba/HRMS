-- operations 000003_inventory_exchange_damage_loss.down.sql
DELETE FROM inv_salary_recoveries WHERE source_type IN ('DAMAGE_LOSS', 'EXCHANGE');
ALTER TABLE inv_salary_recoveries DROP CONSTRAINT inv_salary_recoveries_source_type_check;
ALTER TABLE inv_salary_recoveries ADD CONSTRAINT inv_salary_recoveries_source_type_check CHECK (source_type IN ('SCRAP_RETURN', 'CHARGEABLE_REPLACEMENT'));
-- vouchers are append-only, so the new types cannot be removed once used; the check is only widened back when none exist.
DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM inv_vouchers WHERE voucher_type IN ('EXCHANGE', 'DAMAGE_LOSS')) THEN
        ALTER TABLE inv_vouchers DROP CONSTRAINT inv_vouchers_voucher_type_check;
        ALTER TABLE inv_vouchers ADD CONSTRAINT inv_vouchers_voucher_type_check CHECK (voucher_type IN ('PURCHASE', 'SALE', 'ISSUE', 'RETURN', 'RECEIPT', 'PAYMENT', 'ADJUSTMENT'));
    END IF;
END $$;

-- operations 000003_inventory_exchange_damage_loss.up.sql
-- EXCHANGE and DAMAGE_LOSS become first-class voucher types, and damage/loss/exchange charges
-- can be raised as salary recoveries like scrap returns and chargeable replacements.
ALTER TABLE inv_vouchers DROP CONSTRAINT inv_vouchers_voucher_type_check;
ALTER TABLE inv_vouchers ADD CONSTRAINT inv_vouchers_voucher_type_check
    CHECK (voucher_type IN ('PURCHASE', 'SALE', 'ISSUE', 'RETURN', 'RECEIPT', 'PAYMENT', 'ADJUSTMENT', 'EXCHANGE', 'DAMAGE_LOSS'));
ALTER TABLE inv_salary_recoveries DROP CONSTRAINT inv_salary_recoveries_source_type_check;
ALTER TABLE inv_salary_recoveries ADD CONSTRAINT inv_salary_recoveries_source_type_check
    CHECK (source_type IN ('SCRAP_RETURN', 'CHARGEABLE_REPLACEMENT', 'DAMAGE_LOSS', 'EXCHANGE'));

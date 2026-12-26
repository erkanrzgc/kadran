-- Oturum seçeneği (K-177): bir girişin ne kadar geçerli kaldığı. Var olan
-- kurulumlar bugünkü 8 saatte kalır. TOTP kapatılınca satır silinir, seçenek
-- de varsayılana döner.
ALTER TABLE totp ADD COLUMN session_policy TEXT NOT NULL DEFAULT 'eight-hours'
    CHECK (session_policy IN ('eight-hours', 'seven-days'));

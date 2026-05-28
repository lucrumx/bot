-- +goose Up
-- +goose StatementBegin
CREATE TABLE sideways_positions (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    symbol TEXT NOT NULL,
    side TEXT NOT NULL,
    entry_price DECIMAL(28,12) NOT NULL,
    close_price DECIMAL(28,12),
    quantity DECIMAL(28,12) NOT NULL,
    take_profit DECIMAL(28,12) NOT NULL,
    stop_loss DECIMAL(28,12) NOT NULL,
    status TEXT NOT NULL DEFAULT 'OPEN',
    open_order_id UUID,
    close_order_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ
);

CREATE INDEX idx_sideways_positions_symbol ON sideways_positions(symbol);
CREATE INDEX idx_sideways_positions_status ON sideways_positions(status);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS sideways_positions;
-- +goose StatementEnd

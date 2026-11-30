CREATE TABLE blocks (
                        number      BIGINT PRIMARY KEY,
                        hash        TEXT UNIQUE NOT NULL,
                        parent_hash TEXT NOT NULL,
                        timestamp   TIMESTAMPTZ NOT NULL,
                        tx_count    INT NOT NULL
);

CREATE TABLE transactions (
                              hash         TEXT PRIMARY KEY,
                              block_number BIGINT NOT NULL REFERENCES blocks(number),
                              tx_index     INT NOT NULL,
                              from_addr    TEXT NOT NULL,
                              to_addr      TEXT,
                              value_wei    NUMERIC(78,0) NOT NULL,
                              gas          BIGINT NOT NULL
);

CREATE INDEX idx_tx_from ON transactions (from_addr, block_number DESC, tx_index DESC);
CREATE INDEX idx_tx_to   ON transactions (to_addr,   block_number DESC, tx_index DESC);

CREATE TABLE checkpoints (
                             name       TEXT PRIMARY KEY,
                             last_block BIGINT NOT NULL
);
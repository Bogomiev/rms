CREATE TABLE ecom_orders (
    id UUID,
    number TEXT,
    source TEXT,
    external_id TEXT,
    store_id UUID,
    shipment_store_name TEXT,
    status TEXT,
    address TEXT,
    delivery_method TEXT,
    order_created_at TIMESTAMP,
    delivery_date DATE,
    delivery_time TEXT,
    delivery_time_by TEXT,
    comment TEXT,
    number_items INTEGER,
    amount NUMERIC
);

CREATE TABLE ecom_order_items (
    order_id UUID,
    product_id UUID,
    store_id UUID,
    quantity NUMERIC,
    price NUMERIC,
    amount NUMERIC,
    canceled BOOLEAN,
    line INTEGER
);

CREATE TABLE receipts (
    id UUID,
    number TEXT,
    date TIMESTAMP,
    store_id UUID,
    cash_register_receipt_number INTEGER,
    shift_date DATE,
    shift_number INTEGER,
    cashier TEXT,
    number_items INTEGER,
    amount NUMERIC
);

CREATE TABLE receipt_items (
    receipt_id UUID,
    product_id UUID,
    store_id UUID,
    quantity NUMERIC,
    price NUMERIC,
    amount NUMERIC,
    line INTEGER
);

CREATE TABLE retail_sales_reports (
    order_id UUID,
    store_id UUID,
    number TEXT,
    date TIMESTAMP,
    shift_date DATE,
    shift_number INTEGER,
    amount NUMERIC
);

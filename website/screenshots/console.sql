-- Orders of the last 7 days, newest first
SELECT o.id,
       o.reference,
       c.name AS customer,
       o.status,
       o.total_amount,
       o.created_at
FROM sales.orders o
JOIN sales.customers c ON c.id = o.customer_id
WHERE o.created_at >= now() - interval '7 days'
ORDER BY o.created_at DESC;

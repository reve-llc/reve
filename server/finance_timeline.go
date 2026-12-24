package main

// The Admin timeline uses the original actor and timestamp. Keep private
// document content and conversation bodies in their respective access scopes.
const propertyTimeline = `
SELECT a.property_id,p.name property,u.name actor,a.recorded_at,a.action,a.reference
FROM (
 SELECT j.property_id,w.actor_id actor,w.accepted_at recorded_at,
        'Job · '||j.title||' · '||w.kind AS action,w.job_id AS reference
 FROM job_work_operations w JOIN jobs j ON j.id=w.job_id
 UNION ALL SELECT c.property_id,m.author_id,m.created_at,'Message · '||c.subject,m.id
 FROM chat_messages m JOIN conversations c ON c.id=m.conversation_id
 UNION ALL SELECT property_id,worker_id,created_at,'Claim · '||kind,id FROM worker_claims
 UNION ALL SELECT property_id,resolved_by,resolved_at,'Claim · '||resolution,id FROM worker_claims
 UNION ALL SELECT property_id,worker_id,submitted_at,'Reimbursement submitted',claim_id FROM worker_reimbursements
 UNION ALL SELECT property_id,reviewed_by,reviewed_at,'Reimbursement reviewed',claim_id FROM worker_reimbursements
 UNION ALL SELECT property_id,paid_by,paid_at,'Reimbursement paid',claim_id FROM worker_reimbursements
 UNION ALL SELECT j.property_id,i.assigned_by,i.created_at,'Inspection assigned · '||j.title,i.id
 FROM inspections i JOIN jobs j ON j.id=i.job_id
 UNION ALL SELECT j.property_id,e.actor,e.created_at,'Inspection · '||e.action||' · '||e.severity,i.id
 FROM inspection_events e JOIN inspections i ON i.id=e.inspection JOIN jobs j ON j.id=i.job_id
 UNION ALL SELECT property_id,requested_by,requested_at,'Spending request · '||category,id FROM spending_requests
 UNION ALL SELECT s.property_id,d.decided_by,d.decided_at,'Spending · '||d.decision,s.id
 FROM spending_decisions d JOIN spending_requests s ON s.id=d.request_id
 UNION ALL SELECT i.property_id,r.actor_id,r.recorded_at,'Income receipt · v'||r.version,i.id
 FROM income_receipt_revisions r JOIN income_receipts i ON i.id=r.receipt_id
 UNION ALL SELECT t.property_id,o.actor,o.created_at,'Agreement proposed · '||t.effective,t.id
 FROM finance_terms t JOIN finance_operations o ON o.id=t.id
 UNION ALL SELECT property_id,owner_id,confirmed_at,'Agreement confirmed · '||effective,id FROM finance_terms
 UNION ALL SELECT r.property_id,o.actor,o.created_at,'Rule · '||r.workflow||' v'||r.version||' · '||r.mode,r.id
 FROM finance_rules r JOIN finance_operations o ON o.id=r.id
 UNION ALL SELECT s.property_id,o.actor,o.created_at,'Source · '||s.filename,s.id
 FROM finance_sources s JOIN finance_operations o ON o.id=s.id WHERE s.manager=$1
 UNION ALL SELECT b.property_id,o.actor,o.created_at,'Invoice · '||b.invoice,b.id
 FROM finance_bills b JOIN finance_operations o ON o.id=b.id WHERE b.manager=$1
 UNION ALL SELECT b.property_id,o.actor,e.recorded_at,e.outcome,b.id
 FROM finance_events e JOIN finance_bills b ON b.id=e.event JOIN finance_operations o ON o.id=e.operation WHERE b.manager=$1
 UNION ALL SELECT j.property_id,o.actor,o.created_at,
        CASE WHEN j.reversal_of IS NULL THEN 'Posted' ELSE 'Reversed' END||' · '||j.category||' · '||j.evidence,j.id
 FROM finance_journal j JOIN finance_operations o ON o.id=j.operation
 UNION ALL SELECT j.property_id,o.actor,e.recorded_at,'Charge discussion',j.id
 FROM finance_events e JOIN finance_journal j ON j.id=e.event JOIN finance_operations o ON o.id=e.operation
 UNION ALL SELECT DISTINCT s.property_id,c.manager,c.published_at,'Statement published · '||c.through,c.id
 FROM finance_statements s JOIN finance_closes c ON c.id=s.closing
) a JOIN mine ON mine.property_id=a.property_id JOIN properties p ON p.id=a.property_id
JOIN users u ON u.id=a.actor WHERE a.recorded_at IS NOT NULL
ORDER BY a.recorded_at DESC,a.reference,a.action`

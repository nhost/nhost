-- Downgrading below version 13 deletes all documents and memories. Back up
-- both tables first: upgrading again creates empty tables.
DROP TABLE ai.knowledge_memories;
DROP TABLE ai.knowledge_documents;
DROP FUNCTION ai.stamp_knowledge_content();

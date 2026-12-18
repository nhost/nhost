DROP TRIGGER truncate_knowledge_documents ON ai.knowledge_documents;
DROP TRIGGER truncate_knowledge_memories ON ai.knowledge_memories;
DROP TRIGGER queue_knowledge_documents ON ai.knowledge_documents;
DROP TRIGGER queue_knowledge_memories ON ai.knowledge_memories;
DROP FUNCTION ai.queue_knowledge_content();
DROP TABLE ai.knowledge_passages;
DROP TABLE ai.knowledge_jobs;
DROP TABLE ai.knowledge_generation;

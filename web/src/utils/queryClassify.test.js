/*-------------------------------------------------------------------------
 *
 * pgEdge MCP Client - Query Classifier Tests
 *
 * Copyright (c) 2025 - 2026, pgEdge, Inc.
 * This software is released under The PostgreSQL License
 *
 *-------------------------------------------------------------------------
 */

import { describe, it, expect } from 'vitest';
import {
    isWriteQuery,
    toolMayWrite,
    writeConfirmationSubject,
    describeToolCall,
} from './queryClassify';

describe('isWriteQuery', () => {
    describe('read queries return false', () => {
        it('classifies SELECT as read', () => {
            expect(isWriteQuery('SELECT * FROM users')).toBe(false);
        });

        it('classifies WITH (CTE) as read', () => {
            expect(isWriteQuery('WITH cte AS (SELECT 1) SELECT * FROM cte')).toBe(false);
        });

        it('classifies TABLE as read', () => {
            expect(isWriteQuery('TABLE users')).toBe(false);
        });

        it('classifies VALUES as read', () => {
            expect(isWriteQuery('VALUES (1, 2, 3)')).toBe(false);
        });

        it('classifies EXPLAIN as read', () => {
            expect(isWriteQuery('EXPLAIN SELECT * FROM users')).toBe(false);
        });

        it('classifies SHOW as read', () => {
            expect(isWriteQuery('SHOW search_path')).toBe(false);
        });
    });

    describe('DDL write queries return true', () => {
        it('classifies CREATE as write', () => {
            expect(isWriteQuery('CREATE TABLE users (id int)')).toBe(true);
        });

        it('classifies DROP as write', () => {
            expect(isWriteQuery('DROP TABLE users')).toBe(true);
        });

        it('classifies ALTER as write', () => {
            expect(isWriteQuery('ALTER TABLE users ADD COLUMN name text')).toBe(true);
        });

        it('classifies TRUNCATE as write', () => {
            expect(isWriteQuery('TRUNCATE TABLE users')).toBe(true);
        });
    });

    describe('DML write queries return true', () => {
        it('classifies INSERT as write', () => {
            expect(isWriteQuery('INSERT INTO users (name) VALUES (\'test\')')).toBe(true);
        });

        it('classifies UPDATE as write', () => {
            expect(isWriteQuery('UPDATE users SET name = \'test\'')).toBe(true);
        });

        it('classifies DELETE as write', () => {
            expect(isWriteQuery('DELETE FROM users WHERE id = 1')).toBe(true);
        });
    });

    describe('writes hiding behind a reading first keyword return true', () => {
        it('classifies SELECT ... INTO as write', () => {
            expect(isWriteQuery('SELECT * INTO backup FROM users')).toBe(true);
        });

        it('classifies lowercase select ... into as write', () => {
            expect(isWriteQuery('select id into t2 from t1')).toBe(true);
        });

        it('classifies SELECT ... INTO split across lines as write', () => {
            expect(isWriteQuery('SELECT 1 INTO\nnewtbl')).toBe(true);
        });

        it('classifies a CTE carrying an INSERT as write', () => {
            expect(isWriteQuery(
                'WITH c AS (SELECT 1 AS n) INSERT INTO t SELECT n FROM c',
            )).toBe(true);
        });

        it('classifies a data-modifying CTE with RETURNING as write', () => {
            expect(isWriteQuery(
                'WITH ins AS (INSERT INTO t VALUES (1) RETURNING *) SELECT * FROM ins',
            )).toBe(true);
        });

        it('classifies a CTE carrying an UPDATE as write', () => {
            expect(isWriteQuery(
                'WITH u AS (UPDATE t SET n = 1 RETURNING *) SELECT * FROM u',
            )).toBe(true);
        });

        it('classifies a CTE carrying a DELETE as write', () => {
            expect(isWriteQuery(
                'WITH d AS (DELETE FROM t RETURNING *) SELECT * FROM d',
            )).toBe(true);
        });

        it('classifies a CTE followed by SELECT ... INTO as write', () => {
            expect(isWriteQuery('WITH c AS (SELECT 1) SELECT * INTO t FROM c'))
                .toBe(true);
        });

        it('classifies EXPLAIN ANALYZE of an INSERT as write', () => {
            expect(isWriteQuery('EXPLAIN ANALYZE INSERT INTO t VALUES (1)'))
                .toBe(true);
        });

        it('classifies EXPLAIN (ANALYZE) of an UPDATE as write', () => {
            expect(isWriteQuery('EXPLAIN (ANALYZE, BUFFERS) UPDATE t SET n = 1'))
                .toBe(true);
        });

        it('classifies MERGE as write', () => {
            expect(isWriteQuery(
                'MERGE INTO t USING s ON t.id = s.id '
                + 'WHEN MATCHED THEN UPDATE SET n = s.n',
            )).toBe(true);
        });

        it('is not fooled by an escape string hiding the INTO', () => {
            expect(isWriteQuery("SELECT E'\\'' INTO backup FROM users"))
                .toBe(true);
        });

        it('is not fooled by an escape string before a comma', () => {
            expect(isWriteQuery("SELECT E'a\\'' , x INTO t FROM u")).toBe(true);
        });

        it('sees through a leading comment', () => {
            expect(isWriteQuery('/* harmless */ SELECT * INTO backup FROM users'))
                .toBe(true);
        });

        it('is not fooled by a dollar-quote decoy hiding a DELETE', () => {
            expect(isWriteQuery(
                'SELECT 1 AS x$tag$; DELETE FROM t -- $tag$',
            )).toBe(true);
        });

        it('is not fooled by a tagless dollar-quote decoy hiding a DELETE', () => {
            expect(isWriteQuery('SELECT 1 AS x$$; DELETE FROM t -- $$'))
                .toBe(true);
        });

        it('is not fooled by a dollar-quote decoy hiding a SELECT INTO', () => {
            expect(isWriteQuery(
                'SELECT 1 AS x$tag$ INTO backup FROM users -- $tag$',
            )).toBe(true);
        });
    });

    describe('reads that must not prompt return false', () => {
        it('classifies EXPLAIN without ANALYZE as read', () => {
            expect(isWriteQuery('EXPLAIN INSERT INTO t VALUES (1)')).toBe(false);
        });

        it('classifies EXPLAIN ANALYZE of a SELECT as read', () => {
            expect(isWriteQuery('EXPLAIN (ANALYZE, BUFFERS) SELECT * FROM t'))
                .toBe(false);
        });

        it('ignores a write keyword inside a string literal', () => {
            expect(isWriteQuery(
                'SELECT * FROM audit WHERE action = \'DELETE\'',
            )).toBe(false);
        });

        it('ignores a write keyword inside an escape string literal', () => {
            expect(isWriteQuery(
                "SELECT * FROM audit WHERE action = E'DEL\\'ETE'",
            )).toBe(false);
        });

        it('treats a backslash in a plain literal as an ordinary character', () => {
            expect(isWriteQuery("SELECT * FROM t WHERE path = 'C:\\'"))
                .toBe(false);
        });

        it('ignores a write keyword inside a quoted identifier', () => {
            expect(isWriteQuery('SELECT "delete" FROM t')).toBe(false);
        });

        it('ignores a write keyword that is part of an identifier', () => {
            expect(isWriteQuery('SELECT delete_flag, into_tray FROM t'))
                .toBe(false);
        });

        it('classifies SELECT ... FOR UPDATE as read', () => {
            expect(isWriteQuery('SELECT * FROM t FOR UPDATE')).toBe(false);
        });

        it('classifies SELECT ... FOR NO KEY UPDATE as read', () => {
            expect(isWriteQuery('SELECT * FROM t FOR NO KEY UPDATE')).toBe(false);
        });

        it('classifies SELECT ... FOR SHARE as read', () => {
            expect(isWriteQuery('SELECT * FROM t FOR SHARE')).toBe(false);
        });

        it('classifies a subquery SELECT as read', () => {
            expect(isWriteQuery('SELECT * FROM t WHERE id IN (SELECT id FROM u)'))
                .toBe(false);
        });

        it('sees past a leading line comment on an ordinary read', () => {
            expect(isWriteQuery('-- counting rows\nSELECT count(*) FROM t'))
                .toBe(false);
        });
    });

    describe('case insensitivity', () => {
        it('handles lowercase SELECT', () => {
            expect(isWriteQuery('select * from users')).toBe(false);
        });

        it('handles mixed case SELECT', () => {
            expect(isWriteQuery('Select * From users')).toBe(false);
        });

        it('handles lowercase INSERT', () => {
            expect(isWriteQuery('insert into users values (1)')).toBe(true);
        });

        it('handles mixed case CREATE', () => {
            expect(isWriteQuery('Create Table test (id int)')).toBe(true);
        });
    });

    describe('leading whitespace', () => {
        it('handles leading spaces before SELECT', () => {
            expect(isWriteQuery('   SELECT * FROM users')).toBe(false);
        });

        it('handles leading tabs before INSERT', () => {
            expect(isWriteQuery('\tINSERT INTO users VALUES (1)')).toBe(true);
        });

        it('handles leading newlines before DELETE', () => {
            expect(isWriteQuery('\n  DELETE FROM users')).toBe(true);
        });
    });

    describe('unknown queries treated as write', () => {
        it('classifies GRANT as write', () => {
            expect(isWriteQuery('GRANT SELECT ON users TO role')).toBe(true);
        });

        it('classifies REVOKE as write', () => {
            expect(isWriteQuery('REVOKE ALL ON users FROM role')).toBe(true);
        });

        it('classifies VACUUM as write', () => {
            expect(isWriteQuery('VACUUM users')).toBe(true);
        });

        it('classifies REINDEX as write', () => {
            expect(isWriteQuery('REINDEX TABLE users')).toBe(true);
        });
    });

    describe('edge cases', () => {
        it('returns false for null', () => {
            expect(isWriteQuery(null)).toBe(false);
        });

        it('returns false for undefined', () => {
            expect(isWriteQuery(undefined)).toBe(false);
        });

        it('returns false for empty string', () => {
            expect(isWriteQuery('')).toBe(false);
        });

        it('returns false for non-string (number)', () => {
            expect(isWriteQuery(42)).toBe(false);
        });

        it('returns false for non-string (object)', () => {
            expect(isWriteQuery({})).toBe(false);
        });

        it('returns false for non-string (array)', () => {
            expect(isWriteQuery([])).toBe(false);
        });

        it('returns false for non-string (boolean)', () => {
            expect(isWriteQuery(true)).toBe(false);
        });
    });
});

describe('toolMayWrite', () => {
    const tools = [
        { name: 'query_database' },
        { name: 'custom_writer', annotations: { readOnlyHint: false } },
        { name: 'custom_reader', annotations: { readOnlyHint: true } },
        {
            name: 'destructive_writer',
            annotations: { readOnlyHint: false, destructiveHint: true },
        },
        {
            name: 'select_database_connection',
            annotations: { readOnlyHint: false, destructiveHint: false },
        },
        { name: 'destructive_hint_only', annotations: { destructiveHint: true } },
        { name: 'unannotated' },
    ];

    it('reports true only for an explicit readOnlyHint of false', () => {
        expect(toolMayWrite(tools, 'custom_writer')).toBe(true);
        expect(toolMayWrite(tools, 'destructive_writer')).toBe(true);
        expect(toolMayWrite(tools, 'custom_reader')).toBe(false);
        expect(toolMayWrite(tools, 'destructive_hint_only')).toBe(false);
    });

    it('ignores a tool that explicitly declares itself non-destructive', () => {
        expect(toolMayWrite(tools, 'select_database_connection')).toBe(false);
    });

    it('treats a missing annotation as read-only', () => {
        expect(toolMayWrite(tools, 'unannotated')).toBe(false);
        expect(toolMayWrite(tools, 'query_database')).toBe(false);
    });

    it('handles an unknown tool and a missing tool list', () => {
        expect(toolMayWrite(tools, 'no_such_tool')).toBe(false);
        expect(toolMayWrite(undefined, 'custom_writer')).toBe(false);
        expect(toolMayWrite(null, 'custom_writer')).toBe(false);
    });
});

describe('writeConfirmationSubject', () => {
    const tools = [
        { name: 'query_database' },
        { name: 'custom_writer', annotations: { readOnlyHint: false } },
        { name: 'custom_reader', annotations: { readOnlyHint: true } },
    ];

    it('confirms a write statement and shows the SQL', () => {
        const { needsConfirmation, subject } = writeConfirmationSubject(
            tools, 'query_database', { query: 'DELETE FROM users' });
        expect(needsConfirmation).toBe(true);
        expect(subject).toBe('DELETE FROM users');
    });

    it('does not interrupt a read statement', () => {
        const { needsConfirmation } = writeConfirmationSubject(
            tools, 'query_database', { query: 'SELECT * FROM users' });
        expect(needsConfirmation).toBe(false);
    });

    it('confirms an unclassifiable statement', () => {
        const { needsConfirmation } = writeConfirmationSubject(
            tools, 'query_database', { query: '/* c */ INSERT INTO t VALUES (1)' });
        expect(needsConfirmation).toBe(true);
    });

    it('ignores a query_database call with no query argument', () => {
        expect(writeConfirmationSubject(tools, 'query_database', {})
            .needsConfirmation).toBe(false);
        expect(writeConfirmationSubject(tools, 'query_database', undefined)
            .needsConfirmation).toBe(false);
    });

    // Custom tools can write and were previously never confirmed, because the
    // check was keyed to the query_database tool name.
    it('confirms a custom tool that advertises that it may write', () => {
        const { needsConfirmation, subject } = writeConfirmationSubject(
            tools, 'custom_writer', { id: 7 });
        expect(needsConfirmation).toBe(true);
        expect(subject).toContain('custom_writer');
        expect(subject).toContain('7');
    });

    it('does not confirm a custom tool marked read-only', () => {
        expect(writeConfirmationSubject(tools, 'custom_reader', { id: 7 })
            .needsConfirmation).toBe(false);
    });
});

describe('describeToolCall', () => {
    it('renders a call with no arguments', () => {
        expect(describeToolCall('do_thing', {})).toBe('do_thing()');
        expect(describeToolCall('do_thing', undefined)).toBe('do_thing()');
    });

    it('renders arguments as formatted JSON', () => {
        const text = describeToolCall('do_thing', { a: 1 });
        expect(text).toContain('do_thing');
        expect(text).toContain('"a": 1');
    });
});

/** The Go support of the harness is this project's own code, so it has tests: `node --test "tools/*.test.mjs"`. */

import assert from 'node:assert/strict';
import test from 'node:test';
import go from './stacks/go.mjs';
import { toJUnit } from './go-junit.mjs';

const count = (text, res) => res.reduce((n, re) => n + (text.match(re) || []).length, 0);

test('go.mod: direct and indirect names, and what is replaced', () => {
  const mod = go.manifests[0].read(
    'module example.com/x\n\ngo 1.27.5\n\nrequire example.com/one v1.0.0\n\nrequire (\n\texample.com/two v1.0.0\n\texample.com/three v1.0.0 // indirect\n)\n\nreplace example.com/two => ../two\n',
  );
  assert.deepEqual([...mod.names], ['example.com/one', 'example.com/two', 'example.com/three']);
  assert.equal(mod.elsewhere('example.com/two'), true);
  assert.equal(mod.elsewhere('example.com/one'), false);
});

test('a go test that runs nothing does not count as a run', () => {
  const skips = (line) => go.skipsTests('go', line.split(' '));
  for (const line of ['go test -c ./x', 'go test -list . ./...', 'go test -run=^$ -bench . ./...', 'go test -run ^$ ./...']) assert.equal(skips(line), true, line);
  for (const line of ['go test ./...', 'go test -race -count=1 ./...', 'go test -run TestSave ./internal/store']) assert.equal(skips(line), false, line);
});

test('removing a t.Fatal or a t.Run is seen', () => {
  const before = 'func TestX(t *testing.T) {\n t.Run("a", f)\n if bad { t.Fatalf("x") }\n t.Error("y")\n}';
  assert.equal(count(before, go.weakening.assert), 2);
  assert.equal(count(before, go.weakening.case), 1);
});

test('the report names the failing case, and a package that does not build', () => {
  const xml = toJUnit(
    [
      { Action: 'pass', Package: 'p/a', Test: 'TestOk' },
      { Action: 'fail', Package: 'p/a', Test: 'TestBad/"quoted" <case>' },
      { Action: 'fail', Package: 'p/a' },
      { Action: 'fail', Package: 'p/b' },
      { Action: 'skip', Package: 'p/c' },
    ].map((e) => JSON.stringify(e)).concat('not json'),
  );
  assert.match(xml, /name="TestBad\/&quot;quoted&quot; &lt;case&gt;"><failure\/>/);
  assert.match(xml, /classname="p\/b" name="&lt;the package did not build, or failed outside a case&gt;"><failure\/>/);
  assert.match(xml, /name="TestOk"><\/testcase>/);
  assert.doesNotMatch(xml, /p\/c/);
});

test('a case that ends the process is named, also when another of its package failed', () => {
  const xml = toJUnit(
    [
      { Action: 'run', Package: 'p', Test: 'TestBad' },
      { Action: 'fail', Package: 'p', Test: 'TestBad' },
      { Action: 'run', Package: 'p', Test: 'TestExits' },
      { Action: 'fail', Package: 'p' },
    ].map((e) => JSON.stringify(e)),
  );
  assert.match(xml, /name="TestBad"><failure\/>/);
  assert.match(xml, /name="TestExits"><failure\/>/);
});

-- Run with lua test.lua. All Rex and Workgraph calls stay in memory.
local actions, sent, picks, prompts = {}, {}, {}, {}
local ctx={session_id="session:1",block_id="block:1"}
local target={projectId="demo",issueId="i",version="v1"}
local view={hostId="h",session=ctx.session_id,commandId="uuid",commands={"answer","create","follow-up","import","review"},
  projects={{name="Demo",projectId="demo",stale=false}},
  issues={{target=target,title="Example",ref="demo/i",attention={decisionId="d1",summary="Continue?"},actions={"answer","follow-up","review"}}}}
rex={
 action=function(a) actions[a.name]=a.run end,
 json={encode=function(x) return x end,decode=function(x) return x end},
 ui={
  pick=function(opts) assert(#opts.items>0); return table.remove(picks,1),"cancelled" end,
  input=function(opts) assert(opts.title);return table.remove(prompts,1),"cancelled" end,
 },
 exec=function(argv,opts)
  assert(argv[1]=="/path with space/workg")
  assert(not table.concat(argv," "):match("private"))
  local data=view
  if argv[5]=="submit" then table.insert(sent,opts.stdin);data={hostId="h",state="applied"}
  elseif argv[6]=="details" then
    data={hostId="h",runs={{traceId="t",role="tester",state="failed"}},events={{kind="tool-end",tool="read",summary="Missing file"}}}
  elseif argv[6]=="resolve" then data={hostId="h",action={kind="review",url="https://github.com/example/demo/pull/1",headSha="abc"}}
  end
  return {ok=true,stdout=data}
 end,
}
dofile("workgraph.lua")("/path with space/workg","/profile","h")
assert(actions.workgraph_answer({session_id="other"}).skipped)
assert(actions.workgraph_answer(ctx).skipped)
picks={"1"};assert(actions.workgraph_answer(ctx).skipped)
picks={"1","cancel"};prompts={"private"};assert(actions.workgraph_answer(ctx).skipped)
assert(#sent==0)
picks={"1","t","1","answer","send"};prompts={"private"}
assert(actions.workgraph_inspect(ctx).state=="applied")
assert(#sent==1 and sent[1].action.target==target and sent[1].action.decisionId=="d1")
assert(sent[1].commandId=="uuid" and sent[1].action.instructions=="private")
picks={"1","send"};prompts={"https://example.test/a https://example.test/b"}
actions.workgraph_import(ctx)
assert(#sent[2].action.urls==2)
picks={"1","send"};actions.workgraph_review(ctx)
assert(sent[3].action.headSha=="abc")
view.hostId="different"
assert(not pcall(actions.workgraph_answer,ctx) and #sent==3)

local rehearsal=actions.workgraph_rehearsal
local binding={session=ctx.session_id,profile="/temporary",hostId="sample"}
local answers=0
local original=rex.exec
rex.exec=function(argv,opts)
  if argv[4]=="rehearsal" then
    assert(argv[5]==ctx.session_id and #argv==5)
    return {ok=true,stdout=binding}
  end
  assert(argv[3]==binding.profile and argv[3]~="/profile")
  local result=original(argv,opts)
  result.stdout.hostId="sample"
  if argv[5]=="submit" then
    assert(opts.stdin.hostId=="sample" and opts.stdin.action.decisionId=="d1")
    answers=answers+1
  end
  return result
end
assert(rehearsal({}).skipped)
binding.hostId="h"
assert(rehearsal(ctx).skipped)
binding.hostId="sample"
binding.session="another"
assert(rehearsal(ctx).skipped)
binding.session=ctx.session_id
view.session="another"
assert(rehearsal(ctx).skipped)
view.session=ctx.session_id
table.insert(view.issues,1,{title="Unrelated PR",ref="demo/pr",actions={"review"}})
local pick=rex.ui.pick
rex.ui.pick=function(opts)
  if opts.title=="Choose work" then assert(#opts.items==1 and opts.items[1].title=="Example") end
  return pick(opts)
end
picks={"1","t","1","answer","cancel"};prompts={"private"}
assert(rehearsal(ctx).skipped and answers==0)
picks={"1","t","1","answer","send"};prompts={"private"}
assert(rehearsal(ctx).state=="applied" and answers==1)
view.issues[2].attention=nil
assert(rehearsal(ctx).skipped and answers==1)
print("Rex prompts, cancellation, host checks, drill-down, answers, imports, review and rehearsal isolation passed.")

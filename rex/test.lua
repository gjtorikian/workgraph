-- Run with lua test.lua. All Rex and Workgraph calls stay in memory.
local actions, sent, picks, prompts = {}, {}, {}, {}
local ctx={session_id="session:1",block_id="block:1"}
local stale_delivery=false
local named_url="https://github.com/example/platform/pull/17"
local slack_link="review https://example.slack.com/archives/C0123/p1700000000000001"
local last_picker,host_notices,batch_plan,latest_action,edit_action,previous_request,reply_intent
-- Each step of a flow must use its pick or its text. A value that stays is a step that left the flow.
local function used() assert(#picks==0 and #prompts==0,"a pick or a text was not used") end
local task_links, url_opened, open_error, copied, example_plan
local marked,opened=0,0
local target={projectId="demo",issueId="i",version="v1"}
local view={hostId="h",session=ctx.session_id,commandId="uuid",commands={"run","project-add","project-remove","answer","create","follow-up","import","review"},
  projects={{name="Demo",projectId="demo",stale=false,coordinator="stopped",version="p1"}},
  issues={{target=target,title="Example",ref="demo/i",attention={decisionId="d1",summary="Continue?"},actions={"answer","follow-up","review"}}}}
rex={
 client={perform=function(params)
  assert(params.action=="client.url.open")
  if open_error then return nil,open_error end
  url_opened=params.args.url
  return {opened=true}
 end},
 action=function(a) actions[a.name]=a.run end,
 json={encode=function(x) return x end,decode=function(x) return x end},
 ui={
  pick=function(opts) assert(#opts.items>0); last_picker=opts; return table.remove(picks,1),"cancelled" end,
  input=function(opts) assert(opts.title);copied=opts.value;return table.remove(prompts,1),"cancelled" end,
 },
 exec=function(argv,opts)
  assert(argv[1]=="/path with space/workg")
  assert(not table.concat(argv," "):match("private"))
  local data=view
  if argv[5]=="submit" then table.insert(sent,opts.stdin);data={hostId="h",state="applied"}
  elseif argv[5]=="deliver" then
    assert(argv[6]=="--preview" and argv[7]=="demo/i")
    data={hostId="h",stat="1 file changed",action={kind="deliver",target=stale_delivery and {projectId="demo",issueId="i",version="another"} or target,confirmed=true,
      title="fix: Change",commitMessage="fix: Change the notes\n\nExplain why.",body="- One\n- Two\n- Three",baseBranch="main",repository="example/demo",branch="workgraph/change",tree="abc"}}
  elseif argv[5]=="run" then
    assert(argv[6]=="--preview" and argv[7]=="-")
    if batch_plan then return {ok=true,stdout=batch_plan} end
    if opts.stdin==slack_link then
      assert(not table.concat(argv," "):match("slack.com"))
      return {ok=true,stdout={hostId="h",via="slack",choices={{label="Private review · read-only checkout",
        location="example/platform#17 · bbbbbbbb · via Slack",
        action={kind="review",url=named_url,projectId="tasks",headSha=string.rep("b",40),workspaceVersion="workspace-1"}}}}}
    end
    if opts.stdin==named_url then
      return {ok=true,stdout={hostId="h",choices={{label="Private review · read-only checkout",location=named_url,
        action={kind="review",url=named_url,projectId="tasks",headSha="abc",workspaceVersion="workspace-1"}}}}}
    end
    assert(opts.stdin=="private")
    local choices={}
    for _,path in ipairs({"/a","/b"}) do
      table.insert(choices,{label="Pi in checkout",location=path,action={kind="run",description=opts.stdin,paths={path}}})
    end
    data={hostId="h",choices=choices}
  elseif argv[5]=="status" then data={hostId="h",lines={"Inbox"},hostNotices=host_notices}
  elseif argv[5]=="discover" then
    assert(argv[6]=="--reviews" or argv[6]=="--assigned" or #argv==5)
    data={hostId="h",items={
      {kind="reviews",url="https://github.com/example/demo/pull/1",projectId="demo",project="Demo",title="Review"},
      {kind="assigned",url="https://github.com/example/demo/issues/2",projectId="demo",project="Demo",title="Issue"},
    }}
  elseif argv[6]=="report" then
    data={hostId="h",kind=argv[7],rows={{title="Report",subtitle="Summary",ref="demo/i"}}}
    if argv[7]=="brief" then data.cursor={through=11,usageThrough=2} end
  elseif argv[6]=="read-brief" then
    assert(opts.stdin.hostId=="h" and opts.stdin.cursor.through==11 and opts.stdin.cursor.usageThrough==2)
    marked=marked+1
    data={hostId="h",marked=true}
  elseif argv[6]=="open" then
    assert(argv[7]==(view.issues[1].related and view.issues[1].related.ref or "demo/i"))
    opened=opened+1
  elseif argv[6]=="edit-preview" then
    assert(opts.stdin.hostId=="h" and opts.stdin.target==view.issues[1].target)
    local pr=view.issues[1].pullRequest or {}
    local kind=view.issues[1].canSuggest and "review-again" or "follow-up"
    local action=edit_action or {target=opts.stdin.target,kind=kind,instructions=opts.stdin.instructions,headSha=pr.headSha,url=pr.url}
    data={hostId="h",target=opts.stdin.target,intent=reply_intent,action=action,location="/repos/docs",
      headSha=pr.headSha,url=pr.url,confirmation=action.proposal and action.proposal.confirmation or action.pushReviewedHead and "Edit and push after checks and review" or ""}
  elseif argv[6]=="details" then
    data={hostId="h",editRequest=previous_request,links=task_links,plan=example_plan,runs={{traceId="t",role="tester",state="failed"}},events={{kind="tool-end",tool="read",summary="Missing file"}}}
  elseif argv[6]=="resolve" then data={hostId="h",action=latest_action or {kind="review",projectId="demo",url="https://github.com/example/demo/pull/1",headSha="abc"}}
  end
  return {ok=true,stdout=data}
 end,
}
dofile("workgraph.lua")("/path with space/workg","/profile","h")
assert(actions.workgraph_answer({session_id="other"}).skipped)
assert(actions.workgraph_answer(ctx).skipped)
picks={"1"};assert(actions.workgraph_answer(ctx).skipped)
-- Esc in the text field cancels. No list asks a second question after the text.
picks={"1"};prompts={};assert(actions.workgraph_answer(ctx).skipped)
assert(#sent==0)
-- The answer field starts with the host's draft. Nothing goes out when the operator leaves the field.
view.issues[1].attention.suggestedAnswer="/check make lint"
picks={"1"};prompts={};copied=nil
assert(actions.workgraph_answer(ctx).skipped and copied=="/check make lint" and #sent==0)
view.issues[1].attention.suggestedAnswer=nil
picks={"1"};prompts={};copied="stale"
assert(actions.workgraph_answer(ctx).skipped and copied==nil and #sent==0)
task_links={{label="PR",url=named_url},{label="Source",url="https://github.com/example/platform/pull/11#discussion_r22"}}
picks={"1"}
assert(actions.workgraph_inspect(ctx).skipped and not url_opened)
assert(last_picker.items[2].title=="Open pull request" and last_picker.items[2].subtitle==named_url)
assert(last_picker.items[3].title=="Open original link" and last_picker.items[3].subtitle==task_links[2].url)
picks={"1","link:1"}
assert(actions.workgraph_inspect(ctx).opened and url_opened==named_url)
picks={"1","link:2"}
assert(actions.workgraph_inspect(ctx).opened and url_opened==task_links[2].url)
open_error="Action not supported"
picks={"1","link:1"}
assert(actions.workgraph_inspect(ctx).skipped and copied==named_url and #sent==0)
task_links,open_error=nil,nil
-- The typed answer goes to the host at once.
picks={"1","t","1","answer"};prompts={"private"}
assert(actions.workgraph_inspect(ctx).state=="applied")
assert(#sent==1 and sent[1].action.target==target and sent[1].action.decisionId=="d1")
assert(sent[1].commandId=="uuid" and sent[1].action.instructions=="private")
assert(last_picker.title~="answer · demo/i");used()
picks={"1"};prompts={"https://example.test/a https://example.test/b"}
actions.workgraph_import(ctx)
assert(#sent[2].action.urls==2);used()
-- The review of the chosen work starts with no second list.
picks={"1"};actions.workgraph_review(ctx)
assert(#sent==3 and sent[3].action.headSha=="abc" and last_picker.title=="Choose work");used()
view.hostId="different"
assert(not pcall(actions.workgraph_answer,ctx) and #sent==3)

view.hostId="h"
assert(actions.workgraph_status(ctx).lines[1]=="Inbox")
assert(actions.workgraph_discover({session_id="other"}).skipped)
assert(actions.workgraph_projects(ctx).skipped)
picks={"add"};prompts={}
assert(actions.workgraph_projects(ctx).skipped)
-- A row of the subscription list or of the discovery list names no action.
-- The next list shows the action as its one row. Esc cancels.
picks={"1"};assert(actions.workgraph_projects(ctx).skipped)
assert(#last_picker.items==1 and last_picker.items[1].id=="send" and last_picker.items[1].title:find("Unsubscribe",1,true))
picks={"all","1"};assert(actions.workgraph_discover(ctx).skipped)
assert(#last_picker.items==1 and last_picker.items[1].title=="Queue private review")
assert(#sent==3)
picks={"add"};prompts={"~/private/repo"}
actions.workgraph_projects(ctx)
assert(sent[4].action.kind=="project-add" and sent[4].action.path=="~/private/repo");used()
picks={"1","send"};actions.workgraph_projects(ctx)
assert(sent[5].action.kind=="project-remove" and sent[5].action.confirmed and sent[5].action.version=="p1")
picks={"reviews","1","send"};actions.workgraph_discover(ctx)
assert(sent[6].action.kind=="review" and sent[6].action.headSha=="abc")
picks={"assigned","2","send"};actions.workgraph_discover(ctx)
assert(sent[7].action.kind=="import" and sent[7].action.urls[1]=="https://github.com/example/demo/issues/2")
assert(#sent==7)

assert(actions.workgraph_run({session_id="other"}).skipped)
assert(actions.workgraph_run(ctx).skipped)
prompts={"private"};picks={};assert(actions.workgraph_run(ctx).skipped)
assert(#sent==7 and last_picker.title=="Choose a workspace")
-- The choice of a workspace starts the task.
prompts={"private"};picks={"2"};actions.workgraph_run(ctx)
assert(#sent==8 and sent[8].action.kind=="run" and sent[8].action.paths[1]=="/b");used()
table.insert(view.commands,"deliver")
table.insert(view.issues[1].actions,"deliver")
assert(actions.workgraph_deliver({session_id="other"}).skipped)
-- The delivery list shows the plan. Its first row publishes. Esc cancels.
picks={"1"};assert(actions.workgraph_deliver(ctx).skipped)
assert(last_picker.items[1].id=="send" and last_picker.items[1].detail=="workgraph/change")
assert(last_picker.items[3].title=="fix: Change the notes" and last_picker.items[7].title=="- Three")
reply_intent="deliver"
for _,text in ipairs({"Send it upstream for the team to see","make a PR","commit and push","can you ommit and push","commit and push deliver REF","workg deliver demo/i --preview"}) do
  picks={"1"};prompts={text};assert(actions.workgraph_follow_up(ctx).skipped)
  assert(last_picker.items[1].id=="send" and last_picker.items[1].detail=="workgraph/change")
  used()
end
picks={"1"};prompts={"make a PR"};assert(actions.workgraph_run(ctx).skipped)
assert(#sent==8)
stale_delivery=true
picks={"1"};assert(actions.workgraph_deliver(ctx).skipped)
stale_delivery=false
picks={"1","deliver"};assert(actions.workgraph_inspect(ctx).skipped)
assert(#sent==8)
picks={"1","send"};prompts={"Please make a PR!"};actions.workgraph_follow_up(ctx)
assert(#sent==9 and sent[9].action.kind=="deliver" and sent[9].action.target==target)
reply_intent="work"
picks={"1"};prompts={"don't make a PR"};actions.workgraph_follow_up(ctx)
assert(#sent==10 and sent[10].action.kind=="follow-up");used()
picks={"1","send"};actions.workgraph_deliver(ctx)
assert(#sent==11 and sent[11].action.kind=="deliver")
assert(actions.workgraph_brief({session_id="other"}).skipped)
assert(actions.workgraph_brief(ctx).skipped)
picks={"prs","stats","brief","1"}
actions.workgraph_brief(ctx)
assert(opened==1 and marked==0)
picks={"read"}
assert(actions.workgraph_brief(ctx).marked and marked==1)
local first=view.issues[1]
first.pullRequest={url="https://github.com/example/demo/pull/1",headSha="abc"}
first.canSuggest=true
table.insert(view.commands,"review-again")
table.insert(first.actions,"review-again")
picks={"1","review-again"};prompts={}
assert(actions.workgraph_inspect(ctx).skipped and #sent==11)
picks={"1","review-again"};prompts={"private"}
assert(actions.workgraph_inspect(ctx).state=="applied" and sent[12].action.kind=="review-again")
assert(sent[12].action.instructions=="private" and sent[12].action.headSha=="abc");used()
first.pullRequest.changed=true
picks={"1","review-again"}
assert(actions.workgraph_inspect(ctx).skipped and #sent==12)
first.canSuggest=nil
-- The host found one plan for the new task. One row shows it. Esc cancels.
prompts={named_url};picks={}
assert(actions.workgraph_run(ctx).skipped and #sent==12)
prompts={named_url};picks={"send"}
assert(actions.workgraph_run(ctx).state=="applied" and #sent==13)
local named=sent[13].action
assert(named.kind=="review" and named.projectId=="tasks" and named.url==named_url)
assert(named.workspaceVersion=="workspace-1" and named.headSha=="abc" and named.paths==nil)
prompts={slack_link};picks={}
assert(actions.workgraph_run(ctx).skipped and #sent==13)
assert(#last_picker.items==1 and last_picker.items[1].title=="Queue private review")
assert(last_picker.items[1].subtitle=="example/platform#17 · bbbbbbbb · via Slack")
prompts={slack_link};picks={"send"}
assert(actions.workgraph_run(ctx).state=="applied" and #sent==14)
local resolved=sent[14].action
assert(resolved.kind=="review" and resolved.url==named_url and resolved.headSha==string.rep("b",40))
assert(resolved.workspaceVersion=="workspace-1" and not resolved.description and not resolved.instructions)
local thread_url=slack_link:sub(8).."?thread_ts=1699999999.000001"
picks={"1"};prompts={thread_url}
assert(actions.workgraph_import(ctx).skipped and #sent==14)
view.capabilities={"slack-thread-imports"}
picks={"1"};prompts={}
assert(actions.workgraph_import(ctx).skipped and #sent==14)
picks={"1"};prompts={thread_url}
assert(actions.workgraph_import(ctx).state=="applied" and #sent==15)
assert(sent[15].action.kind=="import" and sent[15].action.urls[1]==thread_url and sent[15].action.projectId=="demo")
table.insert(view.commands,"review-batch")
local second_url=named_url.."1"
local batch={kind="review-batch",description="review "..named_url.."\n"..second_url,items={
  {url=named_url,headSha=string.rep("b",40),title="Limits"},
  {url=second_url,headSha=string.rep("a",40),title="Scopes",after=named_url}
}}
batch_plan={hostId="h",choices={{label="Review 2 pull requests privately",location="1 dependency · no GitHub posts",action=batch}}}
picks={"2","back"};prompts={batch.description}
assert(actions.workgraph_run(ctx).skipped and #sent==15)
assert(last_picker.items[1].id=="start" and #last_picker.items==3)
assert(last_picker.items[3].detail:find("After example/platform#17",1,true))
picks={"start"};prompts={"different"}
assert(actions.workgraph_run(ctx).skipped and #sent==15)
batch_plan.via="slack";picks={"start"};prompts={slack_link}
assert(actions.workgraph_run(ctx).state=="applied" and #sent==16)
assert(sent[16].action==batch)
batch_plan=nil
table.insert(view.commands,"reconcile")
host_notices={{kind="uncertain-effect",noticeId="earlier",summary="Merge refused",canReconcile=true}}
picks={}
assert(actions.workgraph_status(ctx).lines[1]=="Inbox" and #sent==16)
assert(last_picker.items[2].title=="Reconcile merge" and last_picker.items[2].detail:find("No merge",1,true))
picks={"notice:1"}
assert(actions.workgraph_status(ctx).state=="applied" and #sent==17)
assert(sent[17].action.kind=="reconcile" and sent[17].action.receiptId=="earlier")
host_notices=nil
local prev=view.issues[1]
local private={target={projectId="tasks",issueId="t-1",version="1"},ref="tasks/t-1",title="Review",actions={"review-again","follow-up"},canSuggest=false}
view.issues[1]=private
latest_action={kind="review-again",projectId="tasks",target=private.target,url=named_url,headSha=string.rep("d",40)}
-- "Review latest commit" starts the review. It asks no question.
picks={"1","review"}
assert(actions.workgraph_inspect(ctx).state=="applied" and sent[18].action==latest_action)
assert(last_picker.title=="Review");used()
view.issues[1]={target=target,ref="demo/i",title="Plan",actions={"approve-plan"},attention={kind="plan",planId="plan1"}}
example_plan="1. Run checks"
table.insert(view.commands,"approve-plan")
picks={"1"}
assert(actions.workgraph_inspect(ctx).skipped and #sent==18)
picks={"1","approve-plan"}
assert(actions.workgraph_inspect(ctx).state=="applied" and sent[19].action.planId=="plan1" and sent[19].action.kind=="approve-plan")
view.capabilities={"pr-push"}
view.issues[1]={target=target,ref="demo/i",title="Work",actions={"follow-up"},attention={kind="verified"},pullRequest={url=named_url}}
picks={"1"}
assert(actions.workgraph_inspect(ctx).skipped and #sent==19)
picks={"1","push"}
assert(actions.workgraph_inspect(ctx).state=="applied" and sent[20].action.kind=="follow-up" and sent[20].action.instructions=="push")
-- A drafted comment opens the Inbox, where the operator reads and changes
-- the text. Rex posts nothing.
view.issues[1]={target=target,ref="demo/i",title="Question",actions={"follow-up","comment","pull-edits"}}
for id, title in pairs({comment="Post comment…",["pull-edits"]="Start edits…"}) do
  local before=opened
  picks={"1",id}
  actions.workgraph_inspect(ctx)
  local row
  for _, item in ipairs(last_picker.items) do if item.id==id then row=item end end
  assert(row and row.title==title and opened==before+1 and #sent==20)
  -- Later checks count the opens from the start of this file.
  opened=before
end
private.pullRequest={url=named_url,headSha=string.rep("e",40)}
private.reviewTask=true
table.insert(private.actions,"review-edits")
table.insert(view.commands,"review-edits")
view.issues[1]=private
private.related={ref="tasks/t-edit",state="verified locally",title="View edits"}
picks={"1"}
assert(actions.workgraph_inspect(ctx).skipped and last_picker.items[2].title=="View edits")
for _,item in ipairs(last_picker.items) do assert(item.id~="review-edits") end
picks={"1","related"}
actions.workgraph_inspect(ctx)
assert(opened==2 and #sent==20)
private.related={ref="tasks/t-edit",title="View saved edit",state="Verified locally",archived=true}
picks={"1"}
assert(actions.workgraph_inspect(ctx).skipped and last_picker.items[2].title=="View saved edit")
local can_start=false
for _,item in ipairs(last_picker.items) do if item.id=="review-edits" then can_start=true end end
assert(can_start and #sent==20)
private.related=nil
previous_request="Handle all the MEDIUM/LOW work"
edit_action={kind="review-edits",instructions=previous_request,headSha=private.pullRequest.headSha,url=named_url,target=private.target,workspaceVersion="v1"}
picks={"1","review-edits"};prompts={}
assert(actions.workgraph_inspect(ctx).skipped and copied==previous_request and #sent==20)
-- The operator chose the edit action and typed the request. The edits start.
picks={"1","review-edits"};prompts={previous_request}
assert(actions.workgraph_inspect(ctx).state=="applied" and sent[21].action.kind=="review-edits");used()
picks={"1"};prompts={previous_request}
assert(actions.workgraph_follow_up(ctx).state=="applied" and sent[22].action.kind=="review-edits" and sent[22].action.instructions==previous_request)
edit_action.headSha=string.rep("a",40)
picks={"1","review-edits"};prompts={previous_request}
assert(actions.workgraph_inspect(ctx).skipped and #sent==22)
edit_action=nil
picks={"1"};prompts={"Why?"}
assert(actions.workgraph_follow_up(ctx).state=="applied" and sent[23].action.kind=="follow-up");used()
first.canSuggest=true
first.pullRequest.changed=false
view.issues[1]=first
edit_action={kind="follow-up",target=first.target,instructions=previous_request}
picks={"1","review-again"};prompts={previous_request}
assert(actions.workgraph_inspect(ctx).state=="applied" and sent[24].action.kind=="follow-up")
picks={"1"};prompts={previous_request}
assert(actions.workgraph_follow_up(ctx).state=="applied" and sent[25].action.kind=="follow-up" and sent[25].action.instructions==previous_request)
edit_action={kind="follow-up",target=private.target,instructions=previous_request}
picks={"1","follow-up"};prompts={previous_request}
assert(actions.workgraph_inspect(ctx).skipped and #sent==25)
first.canSuggest=nil
view.issues[1]=private
table.insert(view.capabilities,"review-edit-push")
local approve="ok make the edits"
edit_action={kind="review-edits",target=private.target,instructions=approve,url=named_url,
  workspaceVersion="v1",headSha=private.pullRequest.headSha,pushReviewedHead=private.pullRequest.headSha}
picks={"1","review-edits"};prompts={approve}
assert(actions.workgraph_inspect(ctx).skipped and #sent==25)
edit_action.pushReviewedHead=string.rep("b",40)
picks={"1"};prompts={approve}
assert(actions.workgraph_follow_up(ctx).skipped and #sent==25)
edit_action.pushReviewedHead=private.pullRequest.headSha
picks={"1"};prompts={approve}
assert(actions.workgraph_follow_up(ctx).skipped and #sent==25 and last_picker.items[1].title=="Edit and push after checks and review")
picks={"1","send"};prompts={approve}
assert(actions.workgraph_follow_up(ctx).state=="applied" and sent[26].action.pushReviewedHead==private.pullRequest.headSha)
table.insert(view.commands,"pr-actions")
reply_intent="pr-actions"
local request='Merge if CI passes and comment "thanks!"'
local proposal={id="preview",headSha=private.pullRequest.headSha,url=private.pullRequest.url,
  confirmation='All checks passing\n1. Merge using squash\n2. Post comment "thanks!"'}
edit_action={kind="pr-actions",target=private.target,instructions=request,proposal=proposal}
picks={"1"};prompts={request}
assert(actions.workgraph_follow_up(ctx).skipped and #sent==26 and not edit_action.confirmed)
assert(last_picker.items[4].title=='2. Post comment "thanks!"')
picks={"1","confirm"};prompts={request}
assert(actions.workgraph_follow_up(ctx).state=="applied" and sent[27].action.confirmed and sent[27].action.proposal==proposal)
reply_intent=nil
edit_action=nil
view.issues[1]=prev
latest_action=nil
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
picks={"1","t","1","answer"};prompts={}
assert(rehearsal(ctx).skipped and answers==0)
picks={"1","t","1","answer"};prompts={"private"}
assert(rehearsal(ctx).state=="applied" and answers==1)
view.issues[2].attention=nil
assert(rehearsal(ctx).skipped and answers==1)
-- No list has a row that only cancels. Esc cancels each list.
for line in io.lines("workgraph.lua") do assert(not line:find('id="cancel"',1,true),line) end
print("Rex prompts, cancellation, host checks, drill-down, answers, imports, review and rehearsal isolation passed.")

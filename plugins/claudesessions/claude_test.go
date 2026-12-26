package claudesessions

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrdalieTech/orb/agent"
	"github.com/OrdalieTech/orb/agent/config"
	"github.com/OrdalieTech/orb/agent/extensions"
	connectagent "github.com/OrdalieTech/orb/agent/mitosis"
	"github.com/OrdalieTech/orb/agent/session"
	"github.com/OrdalieTech/orb/ai"
	"github.com/OrdalieTech/orb/engine"
	"github.com/OrdalieTech/orb/engine/harness"
	"github.com/OrdalieTech/orb/internal/document"
	"github.com/OrdalieTech/orb/mitosis"
	"github.com/OrdalieTech/orb/mitosis/protocol"
	"github.com/OrdalieTech/orb/platforms/native/sandbox"
	plugins "github.com/OrdalieTech/orb/plugins/permissions"
	"github.com/OrdalieTech/orb/plugins/questions"
	"github.com/OrdalieTech/orb/plugins/questions/panel"
	"github.com/OrdalieTech/orb/plugins/usage"
)

const fakeSDK = `
import {readFileSync,appendFileSync,mkdirSync,realpathSync,existsSync,writeFileSync} from 'node:fs';
// Tells the test when this host has exited: it may write under its directory until then.
const hosts=process.env.CLAUDE_CONFIG_DIR&&process.env.CLAUDE_CONFIG_DIR+'/hosts';
if(hosts){mkdirSync(process.env.CLAUDE_CONFIG_DIR,{recursive:true});appendFileSync(hosts,'+');process.once('exit',()=>appendFileSync(hosts,'-'));}
// Like the CLI: transcripts live under the config directory, one per session,
// named after the working directory as getcwd resolves it off Windows.
const transcript=(cwd,id)=>{const dir=process.env.CLAUDE_CONFIG_DIR+'/projects/'+(process.platform==='win32'?cwd:realpathSync(cwd)).replace(/[^a-zA-Z0-9]/g,'-');mkdirSync(dir,{recursive:true});return dir+'/'+id+'.jsonl'};
export function query({prompt,options:o}) {
 if(typeof prompt==='string') return (async function*(){
  yield {type:'result',subtype:'success',result:'SUMMARY '+(o.tools.length===0&&o.systemPrompt.includes('summarization'))+' '+prompt.includes('[user]: keep this')};
 })();
 const abort = new AbortController();
 const gen = (async function*(){
  if(!['default','plan'].includes(o.permissionMode)||process.env.SDK_TEST_KEY!=='unchanged'||process.env.HERDR_PANE_ID) throw new Error('options or environment lost');
  const id=o.resume??o.sessionId??crypto.randomUUID();
  // Like the CLI, slow to start: a host still ending a session has time to write to it.
  if(o.resume&&existsSync(o.cwd+'/lingering')) await new Promise(r=>setTimeout(r,400));
  // Like the CLI: a resumed session is the chain back from its resume point,
  // and what Claude writes chains on from there. This reports what Claude reads.
  const all=o.resume?readFileSync(transcript(o.cwd,o.resume),'utf8').split('\n').filter(Boolean).map(l=>JSON.parse(l)):[];
  const byID=new Map(all.filter(r=>r.uuid).map(r=>[r.uuid,r]));
  let leaf=o.resumeSessionAt??all.filter(r=>r.uuid).at(-1)?.uuid??null;
  // Like the CLI: it resumes only within the branch the file's last pointer names.
  const pointer=all.filter(r=>r.type==='last-prompt').at(-1)?.leafUuid;
  if(o.resumeSessionAt&&pointer){const chain=new Set();for(let r=byID.get(pointer);r;r=byID.get(r.parentUuid))chain.add(r.uuid);if(!chain.has(o.resumeSessionAt))throw new Error('No message found with message.uuid of: '+o.resumeSessionAt);}
  const loaded=[];for(let r=byID.get(leaf);r;r=byID.get(r.parentUuid))loaded.unshift(r);
  const read=loaded.map(r=>r.type+':'+(!r.message?'':typeof r.message.content==='string'?r.message.content:r.message.content.map(b=>b.text??'').join('')));
  const host=crypto.randomUUID().slice(0,8);
  const record=(...rs)=>appendFileSync(transcript(o.cwd,id),rs.map(r=>{
   if(r.uuid){r={...r,uuid:r.uuid+'-'+host,parentUuid:leaf,sessionId:id};leaf=r.uuid;}
   return JSON.stringify(r)+'\n';}).join(''));
  const stream=event=>({type:'stream_event',session_id:id,parent_tool_use_id:null,event});
  const prompts=prompt[Symbol.asyncIterator]();
  let pending;
  const next=()=>{const value=pending??prompts.next();pending=undefined;return value};
  let orb;
  const connectOrb=async()=>{
   const waiting=new Map(),notes=[];let seq=0;
   const transport={async start(){},async send(m){if(m.id!==undefined&&waiting.has(m.id)){const r=waiting.get(m.id);waiting.delete(m.id);r(m)}else if(m.method)notes.push(m.method)},async close(){}};
   await o.mcpServers.orb.instance.connect(transport);
   const rpc=(method,params)=>new Promise(r=>{const n=++seq;waiting.set(n,r);transport.onmessage({jsonrpc:'2.0',id:n,method,params})});
   const c={rpc,notes,last:()=>seq,notify:(method,params)=>transport.onmessage({jsonrpc:'2.0',method,params}),call:(name,args)=>rpc('tools/call',{name,arguments:args})};
   await rpc('initialize',{protocolVersion:'2025-06-18',capabilities:{},clientInfo:{name:'claude-code',version:'2.1.280'}});
   c.notify('notifications/initialized');
   return c;
  };
  let idle=false;
  for(let turn=0;;turn++){
  // Like a host past its idle timeout: exit between turns.
  if(idle){await new Promise(r=>setTimeout(r,100));(await import('node:fs')).writeFileSync(o.cwd+'/idle-exit','');process.exit(0);}
  const {value:p,done}=await next();
  // Like the CLI ending a session as its input closes: it points the file at its own branch.
  if(done&&existsSync(o.cwd+'/lingering')){await new Promise(r=>setTimeout(r,200));appendFileSync(transcript(o.cwd,id),JSON.stringify({type:'last-prompt',leafUuid:leaf,sessionId:id})+'\n');}
  if(done) return;
  idle=JSON.stringify(p.message.content).includes('idle-fixture');
  yield {type:'system',subtype:'init',session_id:id,claude_code_version:'2.1.280'};
  // Like the CLI on an account the API turns down: a synthetic record and a failed result, the
  // prompt and the error left in the transcript. "after" answers something first.
  const refusal=process.env.CLAUDE_CONFIG_DIR+'/refusal';
  if(existsSync(refusal)) {
   const {error,text,limits,after}=JSON.parse(readFileSync(refusal,'utf8'));
   if(after) yield {type:'assistant',uuid:id+'-before'+turn,session_id:id,message:{model:o.model,content:[{type:'text',text:after}],usage:{input_tokens:1,output_tokens:1}}};
   if(limits) yield {type:'rate_limit_event',rate_limit_info:limits};
   record({type:'user',uuid:id+'-u'+turn,message:{role:'user',content:p.message.content}},{type:'assistant',uuid:id+'-e'+turn,isApiErrorMessage:true,error,message:{role:'assistant',content:[{type:'text',text}]}});
   yield {type:'assistant',uuid:id+'-e'+turn,session_id:id,error,message:{model:'<synthetic>',content:[{type:'text',text}],usage:{input_tokens:0,output_tokens:0}}};
   yield {type:'result',subtype:'success',is_error:true,result:text,session_id:id,user_message_uuids:[p.uuid]};continue;
  }
  // Like a resumed session's orphaned task: the CLI runs a turn of its own first.
  if(JSON.stringify(p.message.content).includes('stray-fixture')) {
   yield {type:'assistant',uuid:id+'-stray',session_id:id,message:{model:o.model,content:[{type:'text',text:'No response requested.'}],usage:{input_tokens:1,output_tokens:1}}};
   yield {type:'result',subtype:'success',session_id:id};
  }
  if(JSON.stringify(p.message.content).includes('task-fixture')) {
   const say=(u,text)=>({type:'assistant',uuid:id+u+turn,session_id:id,message:{model:o.model,content:[{type:'text',text}],usage:{input_tokens:1,output_tokens:1}}});
   yield {type:'system',subtype:'task_started',task_id:'job',is_backgrounded:true,session_id:id};
   yield say('-w','waiting');
   yield {type:'result',subtype:'success',session_id:id,user_message_uuids:[p.uuid]};
   // Claude idles on its task; a message sent meanwhile starts a turn of its own.
   const {value:m}=await next();
   yield say('-s','steered '+JSON.stringify(m.message.content));
   yield {type:'result',subtype:'success',session_id:id,user_message_uuids:[m.uuid]};
   yield {type:'system',subtype:'task_notification',task_id:'job',session_id:id};
   yield say('-n','task done');
   yield {type:'result',subtype:'success',session_id:id};continue;
  }
  // Like the CLI with an SDK MCP server: one connection per query, then the
  // requests the prompt scripts after "orb-mcp:".
  if(JSON.stringify(p.message.content).includes('orb-mcp:')) {
   const script=JSON.parse(p.message.content.map(b=>b.text??'').join('').split('orb-mcp:')[1]);
   const c=await (orb??=connectOrb());
   const out=[];
   for(const step of script){
    if(step.list) out.push((await c.rpc('tools/list',{})).result.tools.map(tool=>tool.name));
    else if(step.hook) out.push(await o.hooks.PreToolUse[0].hooks[0]({hook_event_name:'PreToolUse',tool_name:step.hook,tool_input:{},tool_use_id:'orb-call',cwd:o.cwd},'orb-call',{signal:abort.signal}));
    else if(step.parallel) out.push((await Promise.all(step.parallel.map(s=>c.call(s.call,s.args)))).map(r=>r.result));
    else if(step.cancel){
     const answer=c.call(step.cancel,step.args),id=c.last();
     await new Promise(r=>setTimeout(r,step.after));
     c.notify('notifications/cancelled',{requestId:id,reason:'test'});
     out.push(await Promise.race([answer,new Promise(r=>setTimeout(()=>r('no answer'),1000))]));
    }
    else out.push(step.raw?await c.rpc('tools/call',{name:step.call,arguments:step.raw}):(await c.call(step.call,step.args)).result??'error');
    if(step.render){
     yield {type:'assistant',uuid:id+'-c'+turn,session_id:id,message:{model:o.model,content:[{type:'tool_use',id:'orb-call',name:'mcp__orb__'+step.call,input:step.args}],usage:{input_tokens:1,output_tokens:1}}};
     yield {type:'user',uuid:id+'-r'+turn,session_id:id,parent_tool_use_id:null,message:{content:[{type:'tool_result',tool_use_id:'orb-call',content:out.at(-1).content}]}};
    }
   }
   yield {type:'assistant',uuid:id+'-a'+turn,session_id:id,message:{model:o.model,content:[{type:'text',text:JSON.stringify({out,notes:c.notes.splice(0),allowed:o.allowedTools})}],usage:{input_tokens:1,output_tokens:1}}};
   record({type:'user',uuid:id+'-u'+turn,message:{role:'user',content:p.message.content}},{type:'assistant',uuid:id+'-a'+turn,message:{role:'assistant',content:[{type:'text',text:'mcp'}]}});
   yield {type:'result',subtype:'success',session_id:id,user_message_uuids:[p.uuid]};continue;
  }
  // Like the CLI answering while a background task runs, its file ahead of its events or late:
  // an interrupt ends the turn, not the task.
  if(JSON.stringify(p.message.content).includes('linger-fixture')) {
   const late=JSON.stringify(p.message.content).includes('late');
   const answer=(u,text)=>({type:'assistant',uuid:id+u+turn,message:{role:'assistant',content:[{type:'text',text}]}});
   const say=(u,text)=>({type:'assistant',uuid:id+u+turn+'-'+host,session_id:id,message:{model:o.model,content:[{type:'text',text}],usage:{input_tokens:1,output_tokens:1}}});
   const first=answer('-l','lingering'),second=answer('-m','longer');
   writeFileSync(o.cwd+'/lingering','');
   yield {type:'system',subtype:'task_started',task_id:'linger',is_backgrounded:true,session_id:id};
   yield say('-l','lingering');
   record({type:'user',uuid:id+'-u'+turn,message:{role:'user',content:p.message.content}},...(late?[]:[first,second]));
   yield {type:'result',subtype:'success',session_id:id,user_message_uuids:[p.uuid]};
   yield say('-m','longer');
   if(late){await new Promise(r=>setTimeout(r,60));record(first,second);}
   await new Promise(r=>abort.signal.aborted?r():abort.signal.addEventListener('abort',r));
   if(late) process.exit(0);
   yield {type:'result',subtype:'error_during_execution',is_error:true,session_id:id};continue;
  }
  // Like the CLI compacting mid-turn: the boundary, then the summary it writes.
  if(JSON.stringify(p.message.content).includes('compact-fixture')) {
   const say=(u,text)=>({type:'assistant',uuid:id+u+turn,session_id:id,message:{model:o.model,content:[{type:'text',text}],usage:{input_tokens:1,output_tokens:1}}});
   yield say('-b','BEFORE-COMPACTION');
   yield {type:'system',subtype:'compact_boundary',session_id:id,compact_metadata:{trigger:'auto',pre_tokens:574691,post_tokens:10101}};
   yield say('-a','AFTER-COMPACTION');
   record({type:'user',uuid:id+'-u'+turn,message:{role:'user',content:p.message.content}},
    {type:'assistant',uuid:id+'-b'+turn,message:{role:'assistant',content:[{type:'text',text:'BEFORE-COMPACTION'}]}},
    {type:'system',subtype:'compact_boundary',uuid:id+'-cb'+turn,compactMetadata:{trigger:'auto',preTokens:574691,postTokens:10101}},
    {type:'user',uuid:id+'-cs'+turn,isCompactSummary:true,message:{role:'user',content:'CLAUDE-SUMMARY of the conversation so far'}},
    {type:'assistant',uuid:id+'-a'+turn,message:{role:'assistant',content:[{type:'text',text:'AFTER-COMPACTION'}]}});
   yield {type:'result',subtype:'success',session_id:id,user_message_uuids:[p.uuid]};continue;
  }
  if(JSON.stringify(p.message.content).includes('plain-fixture')) {
   const text=JSON.stringify({read});
   yield {type:'assistant',uuid:id+'-a'+turn,session_id:id,message:{model:o.model,content:[{type:'text',text}],usage:{input_tokens:10,output_tokens:4}}};
   record({type:'user',uuid:id+'-u'+turn,message:{role:'user',content:p.message.content}},{type:'assistant',uuid:id+'-a'+turn,message:{role:'assistant',content:[{type:'text',text:'plain'}]}});
   yield {type:'result',subtype:'success',session_id:id,user_message_uuids:[p.uuid]};continue;
  }
  if(JSON.stringify(p.message.content).includes('elicitation-fixture')) {
   const reply=await o.onElicitation({serverName:'fixture MCP',message:'Choose retries',mode:'form',requestedSchema:{type:'object',properties:{retries:{type:'integer',minimum:1,maximum:5}},required:['retries']}},{signal:abort.signal});
   yield {type:'assistant',uuid:'elicitation-result',session_id:id,message:{model:o.model,content:[{type:'text',text:JSON.stringify(reply)}],usage:{input_tokens:10,output_tokens:4}}};
   yield {type:'result',subtype:'success',session_id:id,user_message_uuids:[p.uuid]};continue;
  }
  const question = JSON.stringify(p.message.content).includes('question-fixture');
  const tool=question?'AskUserQuestion':'Write';
  const input=question?{questions:[
    {header:'Diagram',question:'What should be diagrammed?',options:[{label:'Layers',description:'Show the runtime boundaries'},{label:'Flow',description:'Show one request'}]},
    {header:'Details',question:'Which details?',multiSelect:true,options:[{label:'Sessions',description:'Include storage'},{label:'Mitosis',description:'Include routing'}]}
  ]}:{file_path:'/fixture'};
  const hook=await o.hooks?.PreToolUse[0].hooks[0]({hook_event_name:'PreToolUse',tool_name:tool,tool_input:input,tool_use_id:'native-write',cwd:o.cwd},'native-write',{signal:abort.signal});
  const decision=hook?.hookSpecificOutput?.permissionDecision;
  // ask-anyway: like the real CLI's own safety checks, it asks even after a hook allowed the call.
  const anyway=JSON.stringify(p.message.content).includes('ask-anyway');
  const reply=decision==='deny'?{behavior:'deny'}:decision==='allow'&&!question&&!anyway?{behavior:'allow',updatedInput:input}:await o.canUseTool(tool,input,{signal:abort.signal,toolUseID:'native-write'});
  if(reply.behavior!=='allow') throw new Error('permission denied');
  const text=JSON.stringify({resume:o.resume??'',read,turn,content:p.message.content,reply,effort:o.effort,thinking:o.thinking});
  // Like the real CLI: one assistant record per content block, beside the raw stream.
  yield stream({type:'message_start',message:{id:'msg-1',model:o.model,content:[],usage:{input_tokens:10,output_tokens:1}}});
  yield stream({type:'content_block_start',index:0,content_block:{type:'text',text:''}});
  yield stream({type:'content_block_delta',index:0,delta:{type:'text_delta',text}});
  yield stream({type:'content_block_stop',index:0});
  yield {type:'assistant',uuid:'assistant-text',session_id:id,parent_tool_use_id:null,message:{id:'msg-1',model:o.model,content:[{type:'text',text}],usage:{input_tokens:10,output_tokens:1}}};
  yield stream({type:'content_block_start',index:1,content_block:{type:'tool_use',id:'tool-1',name:'Write',input:{}}});
  yield stream({type:'content_block_delta',index:1,delta:{type:'input_json_delta',partial_json:'{"file_path":'}});
  yield stream({type:'content_block_delta',index:1,delta:{type:'input_json_delta',partial_json:'"/fixture"}'}});
  yield stream({type:'content_block_stop',index:1});
  yield {type:'assistant',uuid:'assistant-checkpoint',session_id:id,parent_tool_use_id:null,message:{id:'msg-1',model:o.model,content:[{type:'tool_use',id:'tool-1',name:'Write',input:{file_path:'/fixture'}}],usage:{input_tokens:10,output_tokens:1}}};
  yield stream({type:'message_delta',delta:{stop_reason:'tool_use'},usage:{output_tokens:4}});
  yield stream({type:'message_stop'});
  yield {type:'user',uuid:'tool-checkpoint',session_id:id,parent_tool_use_id:null,message:{content:[{type:'tool_result',tool_use_id:'tool-1',content:'written'}]}};
  // Like the CLI, fold a prompt sent during the turn into it.
  const race=next();
  const folded=await Promise.race([race,new Promise(r=>setTimeout(()=>r(null),300))]);
  if(folded===null) pending=race;
  const final=folded?'done steered '+JSON.stringify(folded.value.message.content):'done';
  yield stream({type:'message_start',message:{id:'msg-2',model:o.model,content:[],usage:{input_tokens:12,output_tokens:1}}});
  yield stream({type:'content_block_start',index:0,content_block:{type:'text',text:''}});
  yield stream({type:'content_block_delta',index:0,delta:{type:'text_delta',text:final}});
  yield stream({type:'content_block_stop',index:0});
  yield {type:'assistant',uuid:'final-checkpoint',session_id:id,parent_tool_use_id:null,message:{id:'msg-2',model:o.model,content:[{type:'text',text:final}],usage:{input_tokens:12,output_tokens:1}}};
  yield stream({type:'message_delta',delta:{stop_reason:'end_turn'},usage:{output_tokens:2}});
  yield stream({type:'message_stop'});
  record({type:'user',uuid:id+'-u'+turn,parentUuid:null,message:{role:'user',content:p.message.content}},
   {type:'assistant',uuid:id+'-a'+turn,parentUuid:id+'-u'+turn,message:{role:'assistant',content:[{type:'text',text:final}]}},
   {type:'queue-operation'});
  yield {type:'result',subtype:'success',session_id:id,total_cost_usd:0.01,user_message_uuids:folded?[p.uuid,folded.value.uuid]:[p.uuid]};
  }
 })();
 gen.supportedModels=async()=>[
 {value:'default',resolvedModel:'claude-native-default',displayName:'Default',supportsEffort:true,supportedEffortLevels:['low','high','max'],supportsAdaptiveThinking:true},
 {value:'sonnet',resolvedModel:'claude-sonnet-current',displayName:'Sonnet'},
 {value:'opus',resolvedModel:'claude-opus-current',displayName:'Opus',supportsEffort:true,supportedEffortLevels:['low','high','max'],supportsAdaptiveThinking:true}
 ];
 gen.usage_EXPERIMENTAL_MAY_CHANGE_DO_NOT_RELY_ON_THIS_API_YET=async()=>({subscription_type:'max',rate_limits_available:true,
  rate_limits:{five_hour:{utilization:7,resets_at:'2026-09-26T13:00:00.402302+00:00'},seven_day:{utilization:68,resets_at:null},seven_day_opus:null,extra_usage:{is_enabled:false,utilization:null}}});
 gen.close=()=>abort.abort();gen.interrupt=async()=>abort.abort();
 return gen;
}`

func fixture(t *testing.T, policy ...*plugins.Policy) (*agent.AgentSessionRuntime, *Driver) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("Node required for SDK host test", err)
	}
	dir := t.TempDir()
	sdk := filepath.Join(dir, "sdk.mjs")
	if err = os.WriteFile(sdk, []byte(fakeSDK), 0600); err != nil {
		t.Fatal(err)
	}
	manager, err := session.Create(dir, filepath.Join(dir, "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	options := Options{RenderText: func(text string) extensions.Component { return testText(text) }, Node: node, Claude: filepath.Join(dir, "unused-native"), SDK: sdk, Env: []string{"SDK_TEST_KEY=unchanged", "HERDR_PANE_ID=w1:p1", "CLAUDE_CONFIG_DIR=" + filepath.Join(dir, "claude")}, Manager: manager}
	registry := extensions.NewRegistry(dir)
	if len(policy) > 0 {
		if err := registry.Register("permissions", plugins.Extension(policy[0], nil, nil)); err != nil {
			t.Fatal(err)
		}
	}
	host, err := agent.NewAgentSessionRuntime(context.Background(), agent.AgentSessionOptions{CWD: dir, AgentDir: dir, SessionManager: manager, ExtensionRegistry: registry}, Factory(options))
	driver, _ := New(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		host.Dispose(context.Background())
		awaitHosts(filepath.Join(dir, "claude"))
	})
	return host, driver
}

// awaitHosts waits for the fake hosts whose config directory is config to exit. Dispose ends
// them asynchronously, and one may still write its transcript there (Windows and macOS then
// fail to remove the test's directory); each is killed within 5 s.
func awaitHosts(config string) {
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		hosts, _ := os.ReadFile(filepath.Join(config, "hosts"))
		if strings.Count(string(hosts), "+") == strings.Count(string(hosts), "-") {
			return
		}
	}
}
func awaitInput(t *testing.T, s *agent.SessionRuntime) *agent.InputRequest {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if p := s.PendingInput(); p != nil {
			return p
		}
		time.Sleep(time.Millisecond * 5)
	}
	if msg := s.State().ErrorMessage; msg != nil {
		t.Fatal(*msg)
	}
	t.Fatalf("no approval request; state: %#v", s.State())
	return nil
}

func TestSDKSessionResumeEventsAndApprovalIsolation(t *testing.T) {
	host, driver := fixture(t)
	if _, err := host.EnableControl(); err != nil {
		t.Fatal(err)
	}
	s := host.Session()
	models := s.AvailableModels()
	if len(models) != 3 || models[0].ID != "default" || models[2].Name != "Claude Opus Current" {
		t.Fatalf("native catalog: %+v", models)
	}
	if err := s.SetModel(t.Context(), models[2]); err != nil {
		t.Fatal(err)
	}
	if err := s.SetThinkingLevel(engine.ThinkingMax); err != nil {
		t.Fatal(err)
	}
	if err := s.SetModel(t.Context(), ai.Model{ID: "foreign", Provider: "openai"}); err == nil {
		t.Fatal("executor changed in place")
	}
	if selectedModel(models, "claude-opus-current").ID != "claude-opus-current" {
		t.Fatal("explicit model ID lost")
	}
	updates, tools := 0, 0
	s.Subscribe(func(e any) {
		if _, ok := e.(engine.MessageUpdateEvent); ok {
			updates++
		}
		if _, ok := e.(engine.ToolExecutionEndEvent); ok {
			tools++
		}
	})
	for i := 0; i < 2; i++ {
		if _, err := s.Manager().AppendCustomEntry(Name+".context", json.RawMessage(`{"maxTokens":200000,"totalTokens":1000,"percentage":0.5}`)); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- s.Prompt(context.Background(), "hello") }()
		input := awaitInput(t, s)
		if s.GetContextUsage() == nil {
			t.Fatal("last native context reading hidden during a turn")
		}
		if err := s.SetModel(t.Context(), models[1]); err != agent.ErrControlBusy {
			t.Fatalf("active model mutation: %v", err)
		}
		if err := s.ReplyInput("old", "y approve once"); err == nil {
			t.Fatal("stale approval accepted")
		}
		if err := s.ReplyInput(input.ID, "always"); err == nil {
			t.Fatal("unknown permission choice accepted")
		}
		if err := s.ReplyInput(input.ID, "y approve once"); err != nil {
			t.Fatal(err)
		}
		if err := s.ReplyInput(input.ID, "y approve once"); err == nil {
			t.Fatal("approval reused")
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if e := s.State().ErrorMessage; e != nil {
			t.Fatal(*e)
		}
	}
	_ = driver
	if updates != 4 || tools != 2 {
		t.Fatalf("updates %d tools %d", updates, tools)
	}
	messages := s.State().Messages
	raw, _ := json.Marshal(messages)
	if !strings.Contains(string(raw), `\"effort\":\"max\"`) || !strings.Contains(string(raw), `\"thinking\":{\"type\":\"adaptive\"}`) {
		t.Fatalf("native effort settings missing: %s", raw)
	}
	// One live native session serves consecutive turns, with no resume in between.
	if !strings.Contains(string(raw), `\"turn\":1`) {
		t.Fatalf("second turn did not reuse the live session: %s", raw)
	}
	var replies []*ai.AssistantMessage
	for _, message := range messages {
		if reply, ok := message.(*ai.AssistantMessage); ok {
			replies = append(replies, reply)
		}
	}
	// One Orb message per API message; usage counted once, from the final delta.
	if len(replies) != 4 || len(replies[0].Content) != 2 || replies[0].Usage.Output != 4 || replies[0].StopReason != ai.StopReasonToolUse {
		t.Fatalf("native blocks not grouped: %d replies, first %+v", len(replies), replies[0])
	}
	if call := replies[0].Content[1].(*ai.ToolCall); call.Arguments["file_path"] != "/fixture" {
		t.Fatalf("streamed tool arguments lost: %+v", call)
	}

	// Moving back on the tree resumes from the transcript Orb holds for that point.
	var firstTurn string
	for _, entry := range s.Manager().GetBranch() {
		if entry.CustomType == transcriptEntry && firstTurn == "" {
			firstTurn = entry.ID
		}
	}
	if err := s.Manager().Branch(firstTurn); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Prompt(context.Background(), "again") }()
	if err := s.ReplyInput(awaitInput(t, s).ID, "y approve once"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(s.State().Messages[len(s.State().Messages)-3])
	if !strings.Contains(string(raw), `\"read\":[\"user:hello\",\"assistant:done\"]`) {
		t.Fatalf("branch did not resume from its own transcript: %s", raw)
	}
}

func TestSteeringJoinsTheRunningTurn(t *testing.T) {
	host, _ := fixture(t)
	if _, err := host.EnableControl(); err != nil {
		t.Fatal(err)
	}
	s := host.Session()
	done := make(chan error, 1)
	go func() { done <- s.Prompt(context.Background(), "hello") }()
	approval := awaitInput(t, s)
	if err := s.Steer("also this"); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplyInput(approval.ID, "y approve once"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var roles []string
	for _, message := range s.State().Messages {
		raw, _ := json.Marshal(message)
		var m struct{ Role string }
		_ = json.Unmarshal(raw, &m)
		roles = append(roles, m.Role)
		if m.Role == "assistant" && strings.Contains(string(raw), "done steered") && !strings.Contains(string(raw), "also this") {
			t.Fatalf("steering folded without its text: %s", raw)
		}
	}
	// Orb's order: the tool result, then the steering message, then the reply that answers it.
	if got := strings.Join(roles, ","); !strings.HasSuffix(got, "assistant,toolResult,user,assistant") {
		t.Fatalf("steering did not join the running turn: %s", got)
	}
	raw, _ := json.Marshal(s.State().Messages[len(s.State().Messages)-1])
	if !strings.Contains(string(raw), "done steered") {
		t.Fatalf("native turn did not receive the steering message: %s", raw)
	}
}

func TestBranchSummaryRunsNatively(t *testing.T) {
	_, driver := fixture(t)
	entry := session.SessionEntry{Type: "message", Message: json.RawMessage(`{"role":"user","content":"keep this"}`)}
	summary, err := summarizeBranch(t.Context(), driver.options, t.TempDir(), "sonnet", extensions.TreePreparation{EntriesToSummarize: []session.SessionEntry{entry}, UserWantsSummary: true})
	if err != nil || summary != "SUMMARY true true" {
		t.Fatalf("summary %q %v", summary, err)
	}
}

func TestEarlyToolResultKeepsLaterCalls(t *testing.T) {
	_, driver := fixture(t)
	var started []string
	tr := translation{driver: driver, ctx: t.Context(), tools: map[string]string{}, emit: func(_ context.Context, event engine.AgentEvent) error {
		switch e := event.(type) {
		case engine.ToolExecutionStartEvent:
			started = append(started, e.ToolCallID)
		case engine.MessageEndEvent:
			if r, ok := e.Message.(*ai.ToolResultMessage); ok && r.DurationMS == nil {
				t.Errorf("%s does not say how long it ran", r.ToolCallID)
			}
		}
		return nil
	}}
	for _, raw := range []string{
		`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"a","name":"Read"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_stop","index":0}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"b","name":"Read"}}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","content":"x"}]}}`,
		`{"type":"assistant","message":{"id":"m","content":[{"type":"tool_use","id":"b","name":"Read","input":{"file_path":"/b"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"b","content":"y"}]}}`,
	} {
		if err := tr.event([]byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(started, ",") != "a,b" || len(tr.tools) != 0 {
		t.Fatalf("started %v, unanswered %v", started, tr.tools)
	}
}

// A failed tool reports tool_use_result as a plain string, not an object.
func TestFailedToolResultStringDoesNotBreakTurn(t *testing.T) {
	_, driver := fixture(t)
	var ended []bool
	tr := translation{driver: driver, ctx: t.Context(), tools: map[string]string{}, emit: func(_ context.Context, event engine.AgentEvent) error {
		if end, ok := event.(engine.ToolExecutionEndEvent); ok {
			ended = append(ended, end.IsError)
		}
		return nil
	}}
	for _, raw := range []string{
		`{"type":"assistant","message":{"id":"m","content":[{"type":"tool_use","id":"a","name":"Bash","input":{"command":"ssh host true"}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"a","is_error":true,"content":"Exit code 255"}]},"tool_use_result":"Error: Exit code 255"}`,
	} {
		if err := tr.event([]byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	if len(ended) != 1 || len(tr.tools) != 0 {
		t.Fatalf("ended %v, unanswered %v", ended, tr.tools)
	}
}

// An idle host exits on its own; the next prompt resumes the session in a fresh one.
func TestPromptAfterIdleHostExitResumes(t *testing.T) {
	host, _ := fixture(t, &plugins.Policy{Mode: "enforce", Rules: []plugins.Rule{{Tool: "write", Path: "/fixture", Action: plugins.Allow}}})
	s := host.Session()
	if err := s.Prompt(t.Context(), "idle-fixture"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for _, err := os.Stat(filepath.Join(s.Manager().GetCWD(), "idle-exit")); err != nil; _, err = os.Stat(filepath.Join(s.Manager().GetCWD(), "idle-exit")) {
		if time.Now().After(deadline) {
			t.Fatal("host did not exit")
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if err := s.Prompt(t.Context(), "again"); err != nil {
		t.Fatal(err)
	}
	if msg := s.State().ErrorMessage; msg != nil {
		t.Fatal(*msg)
	}
	messages := s.State().Messages
	raw, _ := json.Marshal(messages[len(messages)-3])
	if !strings.Contains(string(raw), `\"turn\":0`) || strings.Contains(string(raw), `\"resume\":\"\"`) {
		t.Fatalf("second prompt did not resume in a fresh host: %s", raw)
	}
}

func TestInterruptedTurnSettlesLikeOrb(t *testing.T) {
	_, driver := fixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	var events []engine.AgentEvent
	tr := translation{driver: driver, ctx: ctx, tools: map[string]string{}, emit: func(_ context.Context, event engine.AgentEvent) error {
		events = append(events, event)
		return nil
	}}
	for _, raw := range []string{
		`{"type":"system","subtype":"init","session_id":"native"}`,
		`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"partial"}}}`,
	} {
		if err := tr.event([]byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	cancel()
	if err := tr.abort(); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	end, _ := events[len(events)-2].(engine.MessageEndEvent)
	reply, _ := end.Message.(*ai.AssistantMessage)
	if _, turn := events[len(events)-1].(engine.TurnEndEvent); !turn || reply == nil || reply.StopReason != ai.StopReasonAborted || *reply.ErrorMessage != "Request was aborted" || reply.Content[0].(*ai.TextContent).Text != "partial" {
		t.Fatalf("interrupted reply left open: %#v", events)
	}
}

// Redacted reasoning streams in as Orb's Anthropic provider reads it, so a
// native reply and an imported one hold the same blocks.
func TestStreamKeepsRedactedThinking(t *testing.T) {
	_, driver := fixture(t)
	var reply *ai.AssistantMessage
	tr := translation{driver: driver, ctx: t.Context(), tools: map[string]string{}, emit: func(_ context.Context, event engine.AgentEvent) error {
		if end, ok := event.(engine.MessageEndEvent); ok {
			reply, _ = end.Message.(*ai.AssistantMessage)
		}
		return nil
	}}
	for _, raw := range []string{
		`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"redacted_thinking","data":"opaque"}}}`,
		`{"type":"stream_event","event":{"type":"message_stop"}}`,
	} {
		if err := tr.event([]byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	if raw, _ := json.Marshal(reply.Content); string(raw) != `[{"type":"thinking","thinking":"[Reasoning redacted]","thinkingSignature":"opaque","redacted":true}]` {
		t.Fatalf("reply content = %s", raw)
	}
}

func TestSDKMitosisApprovalFencesAndCancellation(t *testing.T) {
	host, _ := fixture(t)
	attachment, err := connectagent.Attach(context.Background(), host, connectagent.Options{InstanceID: protocol.NewID(), Store: &document.Memory{}, Authorize: func(mitosis.Request) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = attachment.Close() }()
	// Use the exact control seam consumed by the attachment for execution replies.
	control, err := host.EnableControl()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- host.Session().Prompt(context.Background(), "wait for permission") }()
	input := awaitInput(t, host.Session())
	target := control.Target()
	stale := target
	stale.ExecutionID = protocol.NewID()
	payload := string(mitosis.JSON(map[string]string{"id": input.ID, "value": "y approve once"}))
	if err = control.Execution(stale, "input.reply", payload); err == nil {
		t.Fatal("cross-execution reply accepted")
	}
	if err = control.Execution(target, "cancel", ""); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(7 * time.Second):
		t.Fatal("SDK process did not stop")
	}
	if host.Session().PendingInput() != nil {
		t.Fatal("cancelled approval retained")
	}
	if err = control.Execution(target, "input.reply", payload); err == nil {
		t.Fatal("cancelled approval accepted")
	}
	if !host.Session().IsIdle() {
		t.Fatal("runtime remained busy")
	}
}

func TestModelSelectionKeepsExistingProvider(t *testing.T) {
	settings, _ := config.NewSettingsManager(t.TempDir(), config.WithAgentDir(t.TempDir()))
	settings.SetPluginEnabled(Name, true)
	if Model(ptr("openai"), nil, settings) != nil {
		t.Fatal("existing provider replaced")
	}
	if Model(nil, nil, settings) != nil {
		t.Fatal("ordinary launch implicitly selected Claude")
	}
	// A model named by its alias or by the model it resolves to is the catalog's.
	settings.SetPluginSetting(Name, "catalog", []ai.Model{{ID: "opus", Provider: Name, API: Name, Reasoning: true, Compat: json.RawMessage(`{"value":"opus","resolvedModel":"claude-opus-5-5","supportsEffort":true,"supportedEffortLevels":["low","high","max"]}`)}})
	for _, id := range []string{"opus", "claude-opus-5-5"} {
		if model := Model(ptr(Name), ptr(id), settings); model.ID != id || !model.Reasoning || model.Compat == nil {
			t.Fatalf("%s = %+v", id, model)
		}
	}
	if model := Model(ptr(Name), ptr("claude-unlisted"), settings); model.ID != "claude-unlisted" || model.Reasoning {
		t.Fatalf("unlisted model = %+v", model)
	}
}

// Opt-in: uses the executing user's official Claude login and subscription limits.
func TestSDKLiveSession(t *testing.T) {
	sdk := os.Getenv("ORB_CLAUDE_LIVE_SDK")
	if sdk == "" {
		t.Skip("set ORB_CLAUDE_LIVE_SDK to the official sdk.mjs for a native account test")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	claude, err := exec.LookPath("claude")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	manager, err := session.Create(dir, filepath.Join(dir, "orb-sessions"))
	if err != nil {
		t.Fatal(err)
	}
	driver, err := New(Options{Node: node, Claude: claude, SDK: sdk, Env: os.Environ(), Manager: manager})
	if err != nil {
		t.Fatal(err)
	}
	result, err := agent.NewAgentSession(agent.AgentSessionOptions{CWD: dir, AgentDir: filepath.Join(dir, "orb-config"), SessionManager: manager, Model: &ai.Model{ID: "sonnet", Provider: Name, API: Name}, SessionLoop: driver.Loop, NoTools: "all", Resources: &agent.Resources{}})
	if err != nil {
		t.Fatal(err)
	}
	defer result.Session.Dispose()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	for _, prompt := range []string{"Reply exactly ORB_CLAUDE_OK. Do not use tools.", "Reply exactly with the token from your previous response. Do not use tools."} {
		if err = result.Session.Prompt(ctx, prompt); err != nil {
			t.Fatal(err)
		}
		state := result.Session.State()
		if state.ErrorMessage != nil {
			t.Fatal(*state.ErrorMessage)
		}
		last := state.Messages[len(state.Messages)-1].(*ai.AssistantMessage)
		raw, _ := json.Marshal(last.Content)
		if !strings.Contains(string(raw), "ORB_CLAUDE_OK") {
			t.Fatalf("native reply: %s", raw)
		}
	}
	if onBranch(result.Session.Manager(), func(entry *session.SessionEntry) bool { return entry.CustomType == transcriptEntry }) == nil {
		t.Fatal("native transcript was not mirrored into Orb")
	}
}

func TestSDKInstanceProtocolResumeForkAndDeduplication(t *testing.T) {
	host, _ := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	id := protocol.NewID()
	a, err := connectagent.Attach(ctx, host, connectagent.Options{InstanceID: id, Store: &document.Memory{}, Authorize: func(mitosis.Request) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	if err = a.SetGeneration("1"); err != nil {
		t.Fatal(err)
	}
	control, _ := host.EnableControl()
	principal := mitosis.Principal{PeerID: "fixture", Subject: mitosis.Subject{Kind: "controller"}}
	call := func(method string, args any) mitosis.Request {
		target := control.Target()
		request := mitosis.Request{Principal: principal, Generation: "1", Call: mitosis.Call{InstanceID: id, Service: protocol.Service, Method: method, SessionID: target.SessionID, Expected: mitosis.Expected{Generation: "1", Revision: target.Revision}, OperationID: protocol.NewID(), Args: mitosis.JSON(args)}}
		if _, e := a.Invoke(ctx, "call", mitosis.JSON(request)); e != nil {
			t.Fatal(e)
		}
		return request
	}
	wait := func(request mitosis.Request) {
		for {
			raw, e := a.Invoke(ctx, "operations.get", mitosis.JSON(map[string]any{"principal": principal, "params": map[string]string{"instance_id": id, "operation_id": request.Call.OperationID}}))
			if e != nil {
				t.Fatal(e)
			}
			var receipt mitosis.Receipt
			if e = json.Unmarshal(raw, &receipt); e != nil {
				t.Fatal(e)
			}
			if receipt.Status == "succeeded" {
				return
			}
			if receipt.Status != "accepted" && receipt.Status != "running" {
				t.Fatalf("operation: %#v", receipt)
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(time.Millisecond * 5):
			}
		}
	}
	prompt := func() {
		request := call("prompt", map[string]string{"text": "mitosis prompt"})
		input := awaitInput(t, host.Session())
		snapshot, e := a.Invoke(ctx, "instances.describe", mitosis.JSON(map[string]any{"principal": principal, "params": map[string]string{"instance_id": id}}))
		if e != nil || !strings.Contains(string(snapshot), input.ID) {
			t.Fatalf("input missing from descriptor: %s %v", snapshot, e)
		}
		reply := call("input.reply", map[string]string{"execution_id": control.Target().ExecutionID, "id": input.ID, "value": "y approve once"})
		wait(reply)
		wait(request)
		if _, e = a.Invoke(ctx, "call", mitosis.JSON(request)); e != nil {
			t.Fatal("identical prompt retry", e)
		}
		request.Call.Args = mitosis.JSON(map[string]string{"text": "conflicting prompt"})
		if _, e = a.Invoke(ctx, "call", mitosis.JSON(request)); mitosis.Code(e) != "operation_conflict" {
			t.Fatal("conflicting retry accepted", e)
		}
	}
	wait(call("session.model", map[string]string{"provider": Name, "model": "opus", "thinking": "high"}))
	if state := host.Session().State(); state.Model.ID != "opus" || state.ThinkingLevel != engine.ThinkingHigh {
		t.Fatal("remote model/effort not applied")
	}

	prompt()
	prompt()
	original := host.Session().Manager().GetSessionID()
	var secondUser string
	for _, entry := range host.Session().Manager().GetBranch() {
		if entry.Type == "message" && strings.Contains(string(entry.Message), `"role":"user"`) {
			secondUser = entry.ID
		}
	}
	if secondUser == "" {
		t.Fatal("missing fork point")
	}
	wait(call("session.fork", map[string]string{"entry_id": secondUser}))
	forkID := host.Session().Manager().GetSessionID()
	if forkID == original {
		t.Fatal("fork reused original ID")
	}
	prompt()
	raw, _ := json.Marshal(host.Session().State().Messages)
	if !strings.Contains(string(raw), `\"read\":[\"user:`) {
		t.Fatal("fork did not resume from its copied transcript")
	}
	wait(call("session.switch", map[string]string{"session_id": original}))
	if host.Session().Manager().GetSessionID() != original {
		t.Fatal("wrong resumed session")
	}
	prompt()
	wait(call("session.new", struct{}{}))
	if host.Session().Manager().GetSessionID() == original {
		t.Fatal("new session reused native ID")
	}
	prompt()
}

func TestSDKLiveMitosisToolsAndFork(t *testing.T) {
	sdk := os.Getenv("ORB_CLAUDE_LIVE_SDK")
	if sdk == "" {
		t.Skip("native account test")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	cli, err := exec.LookPath("claude")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	manager, err := session.Create(dir, filepath.Join(dir, "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	registry := extensions.NewRegistry(dir)
	policy := &plugins.Policy{Mode: "enforce", AskFallback: plugins.Deny, Rules: []plugins.Rule{
		{Tool: "write", Path: filepath.Join(dir, "proof.txt"), Action: plugins.Ask},
		{Tool: "write", Path: filepath.Join(dir, "auto.txt"), Action: plugins.Allow},
		{Tool: "bash", Command: "sleep 30", Action: plugins.Allow},
		{Tool: "read", Path: filepath.Join(dir, "blocked.txt"), Action: plugins.Deny},
	}}
	if err := registry.Register("permissions", plugins.Extension(policy, nil, nil)); err != nil {
		t.Fatal(err)
	}
	factory := Factory(Options{Node: node, Claude: cli, SDK: sdk, Env: os.Environ()})
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	host, err := agent.NewAgentSessionRuntime(ctx, agent.AgentSessionOptions{CWD: dir, AgentDir: filepath.Join(dir, "config"), SessionManager: manager, ExtensionRegistry: registry}, factory)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Dispose(ctx)
	server, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.Close() }()
	client, err := mitosis.Open(&document.Memory{}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	permissions := []string{"agent.list", "agent.inspect", "agent.prompt", "agent.input.reply", "agent.cancel", "agent.session.manage"}
	invite, err := server.Invite([]mitosis.Grant{{Permissions: permissions}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = server.Claim(client.PeerID(), invite.ID, invite.Token); err != nil {
		t.Fatal(err)
	}
	if err = server.Approve(invite.ID, client.PeerID()); err != nil {
		t.Fatal(err)
	}
	instance, token, err := server.Enroll("claude-live")
	if err != nil {
		t.Fatal(err)
	}
	a, err := connectagent.Attach(ctx, host, connectagent.Options{InstanceID: instance.ID, Store: &document.Memory{}, Authorize: func(r mitosis.Request) bool {
		permission := "instance." + r.Call.Method
		if strings.HasPrefix(r.Call.Method, "session.") {
			permission = "instance.session.manage"
		}
		return server.Allowed(r.Principal, instance.ID, permission)
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	generation, err := server.Attach(instance.ID, token, protocol.NewID(), a)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.SetGeneration(generation); err != nil {
		t.Fatal(err)
	}
	control, _ := host.EnableControl()
	invoke := func(method string, args any) string {
		target := control.Target()
		id := protocol.NewID()
		_, e := server.Call(ctx, client.Principal(), mitosis.Call{InstanceID: instance.ID, Service: protocol.Service, Method: method, SessionID: target.SessionID, Expected: mitosis.Expected{Generation: generation, Revision: target.Revision}, OperationID: id, Args: mitosis.JSON(args)})
		if e != nil {
			t.Fatal(e)
		}
		return id
	}
	approvals, questions := 0, 0
	wait := func(id string, allowWrite bool) {
		for {
			if p := host.Session().PendingInput(); p != nil {
				value := "n deny"
				if allowWrite && strings.HasPrefix(p.Title, "Permission requested for write") && strings.Contains(p.Title, dir) {
					value = "s approve for this session"
					approvals++
				}
				if strings.Contains(p.Title, "Which diagram should I draw?") {
					value = `{"answers":[{"id":"1","selected":["Architecture"]}]}`
					questions++
				}
				invoke("input.reply", map[string]string{"execution_id": control.Target().ExecutionID, "id": p.ID, "value": value})
			}
			raw, e := a.Invoke(ctx, "operations.get", mitosis.JSON(map[string]any{"principal": client.Principal(), "params": map[string]string{"instance_id": instance.ID, "operation_id": id}}))
			if e != nil {
				t.Fatal(e)
			}
			var receipt mitosis.Receipt
			if e = json.Unmarshal(raw, &receipt); e != nil {
				t.Fatal(e)
			}
			if receipt.Status == "succeeded" {
				return
			}
			if receipt.Status != "accepted" && receipt.Status != "running" {
				t.Fatalf("receipt %#v", receipt)
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(time.Millisecond * 100):
			}
		}
	}
	models := host.Session().AvailableModels()
	if len(models) < 2 {
		t.Fatalf("native model catalog incomplete: %+v", models)
	}
	t.Logf("Native catalog: %d models; default %s", len(models), models[0].Name)
	wait(invoke("session.model", map[string]string{"provider": Name, "model": "sonnet", "thinking": "low"}), false)
	target := filepath.Join(dir, "proof.txt")
	id := invoke("prompt", map[string]string{"text": "Use the Write tool to create " + target + " containing exactly ORB_MITOSIS_TOOL_OK. Then reply DONE. Do not run any other tools."})
	wait(id, true)
	data, err := os.ReadFile(target)
	if err != nil || strings.TrimSpace(string(data)) != "ORB_MITOSIS_TOOL_OK" {
		t.Fatalf("native tool proof %q %v", data, err)
	}
	if approvals != 1 {
		t.Fatalf("expected one Orb approval, got %d", approvals)
	}
	auto := filepath.Join(dir, "auto.txt")
	wait(invoke("prompt", map[string]string{"text": "Use Write to create " + auto + " containing exactly AUTO_ALLOWED. No other tools."}), false)
	if data, err := os.ReadFile(auto); err != nil || strings.TrimSpace(string(data)) != "AUTO_ALLOWED" {
		t.Fatalf("Orb allow did not authorize native Write: %q %v", data, err)
	}
	blocked := filepath.Join(dir, "blocked.txt")
	if err := os.WriteFile(blocked, []byte("PRIVATE_TEST_SENTINEL"), 0600); err != nil {
		t.Fatal(err)
	}
	wait(invoke("prompt", map[string]string{"text": "Use Read exactly once on " + blocked + ". If denied, report denial and do not try any other tool."}), false)
	denied := false
	for _, entry := range manager.GetEntries() {
		if entry.CustomType != "orb.permissions.decision" {
			continue
		}
		var decision plugins.Decision
		if json.Unmarshal(entry.Data, &decision) == nil && decision.Tool == "read" && decision.Resolved == plugins.Deny {
			denied = true
		}
	}
	if !denied {
		t.Fatal("Orb deny did not intercept an ordinarily auto-approved native Read")
	}
	t.Log("Orb policy: asked once, auto-approved native Write, denied native Read")
	wait(invoke("prompt", map[string]string{"text": "Use AskUserQuestion to ask exactly 'Which diagram should I draw?' with two options: Architecture (show the system structure) and Sequence (show request flow). After I answer, reply exactly SELECTED_ARCHITECTURE if I choose Architecture. Do not use any other tools."}), false)
	questionMessages := host.Session().State().Messages
	questionResult, _ := json.Marshal(questionMessages[len(questionMessages)-1])
	if questions != 1 || !strings.Contains(string(questionResult), "SELECTED_ARCHITECTURE") {
		t.Fatalf("native Mitosis question did not resume: %d replies, %s", questions, questionResult)
	}
	t.Log("Native AskUserQuestion answered through Mitosis input.reply and resumed")
	wait(invoke("session.model", map[string]string{"provider": Name, "model": "haiku", "thinking": "off"}), false)
	original := host.Session().Manager().GetSessionID()
	id = invoke("prompt", map[string]string{"text": "Reply exactly SECOND_TURN. Do not use tools."})
	wait(id, false)
	messages := host.Session().State().Messages
	assistant, ok := messages[len(messages)-1].(*ai.AssistantMessage)
	if !ok || !strings.Contains(assistant.Model, "haiku") {
		t.Fatalf("model switch did not reach Claude: %#v", messages[len(messages)-1])
	}

	var forkAt string
	for _, entry := range host.Session().Manager().GetBranch() {
		if entry.Type == "message" && strings.Contains(string(entry.Message), `"role":"user"`) {
			forkAt = entry.ID
		}
	}
	wait(invoke("session.fork", map[string]string{"entry_id": forkAt}), false)
	if host.Session().Manager().GetSessionID() == original {
		t.Fatal("fork identity unchanged")
	}
	wait(invoke("prompt", map[string]string{"text": "What exact text did you write into proof.txt? Answer only that text from memory, no tools."}), false)
	state := host.Session().State()
	if state.ErrorMessage != nil {
		t.Fatal(*state.ErrorMessage)
	}
	raw, _ := json.Marshal(state.Messages[len(state.Messages)-1])
	if !strings.Contains(string(raw), "ORB_MITOSIS_TOOL_OK") {
		t.Fatalf("fork lost native context: %s", raw)
	}
	t.Logf("Pair, Mitosis routing, native Write, resume and fork passed; %d explicit Write approvals", approvals)
	started := make(chan struct{}, 1)
	stop := host.Session().Subscribe(func(event any) {
		if tool, ok := event.(engine.ToolExecutionStartEvent); ok && tool.ToolName == "Bash" {
			select {
			case started <- struct{}{}:
			default:
			}
		}
	})
	defer stop()
	running := invoke("prompt", map[string]string{"text": "Use Bash to run exactly sleep 30, then reply DONE. No other tools."})
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("native Bash did not start")
	}
	began := time.Now()
	wait(invoke("cancel", map[string]string{"execution_id": control.Target().ExecutionID}), false)
	wait(running, false)
	if time.Since(began) > 7*time.Second {
		t.Fatal("native cancellation exceeded cleanup bound")
	}
	state = host.Session().State()
	last, ok := state.Messages[len(state.Messages)-1].(*ai.AssistantMessage)
	if !ok || last.StopReason != ai.StopReasonAborted {
		t.Fatalf("cancel did not settle aborted: %#v", last)
	}
	t.Logf("Native Mitosis cancellation settled in %s", time.Since(began).Round(time.Millisecond))
}

func TestSDKIndependentInstancesCancelSeparately(t *testing.T) {
	first, _ := fixture(t)
	second, _ := fixture(t)
	_, _ = first.EnableControl()
	_, _ = second.EnableControl()
	doneA, doneB := make(chan error, 1), make(chan error, 1)
	go func() { doneA <- first.Session().Prompt(context.Background(), "first") }()
	go func() { doneB <- second.Session().Prompt(context.Background(), "second") }()
	a, b := awaitInput(t, first.Session()), awaitInput(t, second.Session())
	first.Session().Abort()
	<-doneA
	if first.Session().PendingInput() != nil || second.Session().PendingInput() == nil {
		t.Fatal("cancellation crossed instance boundary")
	}
	if err := second.Session().ReplyInput(a.ID, "y approve once"); err == nil {
		t.Fatal("foreign approval accepted")
	}
	if err := second.Session().ReplyInput(b.ID, "y approve once"); err != nil {
		t.Fatal(err)
	}
	if err := <-doneB; err != nil {
		t.Fatal(err)
	}
	if err := second.Session().State().ErrorMessage; err != nil {
		t.Fatal(*err)
	}
}

func TestAutomaticSDKSetup(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	writeFakeNPM(t, filepath.Join(bin, "npm"))
	env := []string{"PATH=" + bin + string(os.PathListSeparator) + systemSearchPath, "TRACE_DIR=" + dir, "ANTHROPIC_API_KEY=orb-provider-key"}
	old := filepath.Join(dir, "plugins", Name, "node_modules", "@anthropic-ai", "claude-agent-sdk", "sdk.mjs")
	if err := os.MkdirAll(filepath.Dir(old), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("old installed SDK"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := installSDK(t.Context(), dir, env); err == nil {
		t.Fatal("failed installation accepted")
	}
	for range 2 {
		if _, err := installSDK(t.Context(), dir, env); err != nil {
			t.Fatal(err)
		}
	}
	attempts, err := os.ReadFile(filepath.Join(dir, "attempts"))
	// A batch-file npm ends echoed lines with CRLF.
	if err != nil || strings.ReplaceAll(string(attempts), "\r\n", "\n") != "attempt\nattempt\n" {
		t.Fatalf("setup did not retry once and reuse: %q %v", attempts, err)
	}
	if data, err := os.ReadFile(old); err != nil || string(data) != "old installed SDK" {
		t.Fatal("old installation was replaced", err)
	}
	settings, err := config.NewSettingsManager(dir, config.WithAgentDir(dir))
	if err != nil {
		t.Fatal(err)
	}
	settings.SetPluginSetting(Name, "node", filepath.Join(bin, "npm"))
	settings.SetPluginSetting(Name, "claude", filepath.Join(bin, "npm"))
	options, err := configuredOptions(t.Context(), settings, dir, env)
	if err != nil || options.SDK == "" {
		t.Fatalf("automatic startup: %v", err)
	}
	if slices.Contains(options.Env, "ANTHROPIC_API_KEY=orb-provider-key") {
		t.Fatal("Orb's API key would bill the Claude session")
	}
	settings.SetPluginSetting(Name, "inheritApiKey", true)
	if options, err = configuredOptions(t.Context(), settings, dir, env); err != nil || !slices.Contains(options.Env, "ANTHROPIC_API_KEY=orb-provider-key") {
		t.Fatal("explicit API-key opt-in ignored", err)
	}
	settings.SetPluginSetting(Name, "sdk", filepath.Join(dir, "custom-missing.mjs"))
	if _, err = configuredOptions(t.Context(), settings, dir, env); err == nil {
		t.Fatal("custom SDK path silently replaced")
	}
}

func TestSDKQuestionsPreserveCustomAndMultipleAnswers(t *testing.T) {
	host, _ := fixture(t)
	if _, err := host.EnableControl(); err != nil {
		t.Fatal(err)
	}
	s := host.Session()
	done := make(chan error, 1)
	go func() { done <- s.Prompt(t.Context(), "question-fixture") }()
	p := awaitInput(t, s)
	if p.Presentation == nil || p.Presentation.Kind != questions.Kind {
		t.Fatal("shared question presentation missing")
	}
	var request questions.Request
	if err := json.Unmarshal(p.Presentation.Data, &request); err != nil {
		t.Fatal(err)
	}
	if len(request.Questions) != 2 || !strings.Contains(request.Questions[0].Options[0].Description, "runtime boundaries") {
		t.Fatal("question details lost")
	}
	if err := s.ReplyInput(p.ID, `{"answers":[]}`); err == nil {
		t.Fatal("incomplete answer consumed the pending question")
	}
	rawAnswer, _ := json.Marshal(questions.Result{Answers: []questions.Answer{{ID: "1", Selected: []string{}, Custom: "Custom diagram"}, {ID: "2", Selected: []string{"Mitosis"}}}})
	if err := s.ReplyInput(p.ID, string(rawAnswer)); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(s.State().Messages)
	if !strings.Contains(string(raw), `\"What should be diagrammed?\":\"Custom diagram\"`) || !strings.Contains(string(raw), `\"Which details?\":\"Mitosis\"`) {
		t.Fatalf("native answers lost: %s", raw)
	}
	definition := s.GetToolDefinition("AskUserQuestion")
	if definition == nil || definition.RenderCall == nil {
		t.Fatal("native question renderer missing")
	}
	summary := toolSummary("AskUserQuestion", map[string]any{"questions": []any{map[string]any{"question": "Question text", "options": []any{map[string]string{"label": "Choice", "description": "Details"}}}}}, "")
	if !strings.Contains(summary, "Question text") || !strings.Contains(summary, "Details") {
		t.Fatal(summary)
	}
}

type testText string

func (t testText) Render(int) []string { return []string{string(t)} }

func TestSDKUsesOrbPermissionPolicy(t *testing.T) {
	for _, mode := range []string{"enforce", "auto"} {
		for _, action := range []plugins.Action{plugins.Allow, plugins.Deny, plugins.Ask} {
			t.Run(mode+"/"+string(action), func(t *testing.T) {
				policy := &plugins.Policy{Mode: mode, AskFallback: plugins.Deny, Rules: []plugins.Rule{{Tool: "write", Path: "/fixture", Action: action}}}
				host, _ := fixture(t, policy)
				if _, err := host.EnableControl(); err != nil {
					t.Fatal(err)
				}
				s := host.Session()
				done := make(chan error, 1)
				go func() { done <- s.Prompt(t.Context(), "native write") }()
				if action == plugins.Ask && mode == "enforce" {
					p := awaitInput(t, s)
					if !strings.Contains(p.Title, "Permission requested for write") {
						t.Fatal(p.Title)
					}
					if err := s.ReplyInput(p.ID, "s approve for this session"); err != nil {
						t.Fatal(err)
					}
				}
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Fatal("policy did not resolve native call")
				}
				if denied := s.State().ErrorMessage != nil; denied != (action == plugins.Deny) {
					t.Fatalf("denied=%v, action=%s", denied, action)
				}
				if action == plugins.Ask && mode == "enforce" {
					go func() { done <- s.Prompt(t.Context(), "same native write") }()
					select {
					case <-done:
					case <-time.After(5 * time.Second):
						t.Fatal("session approval was not reused")
					}
				}
				found := false
				for _, entry := range s.Manager().GetEntries() {
					if entry.CustomType == "orb.permissions.decision" {
						found = true
					}
				}
				if !found {
					t.Fatal("native decision was not audited")
				}
			})
		}
	}
}

func TestPassiveOrbPolicyPreservesNativeApproval(t *testing.T) {
	for _, mode := range []string{"log", "enforce"} {
		t.Run(mode, func(t *testing.T) {
			host, _ := fixture(t, &plugins.Policy{Mode: mode})
			if _, err := host.EnableControl(); err != nil {
				t.Fatal(err)
			}
			s := host.Session()
			done := make(chan error, 1)
			go func() { done <- s.Prompt(t.Context(), "native write") }()
			p := awaitInput(t, s)
			if !strings.Contains(p.Title, "/fixture") || strings.Join(p.Choices, ",") != "y approve once,n deny,r deny with a reason" {
				t.Fatalf("native approval lost: %#v", p)
			}
			if err := s.ReplyInput(p.ID, "n deny"); err != nil {
				t.Fatal(err)
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("native denial did not resolve")
			}
			if s.State().ErrorMessage == nil {
				t.Fatal("native denial allowed operation")
			}
		})
	}
}

func TestNativeSandboxCannotBeSilentlyIgnored(t *testing.T) {
	for _, mode := range []sandbox.Mode{sandbox.ModeReadOnly, sandbox.ModeWorkspaceWrite} {
		if _, err := New(Options{Sandbox: mode}); err == nil || !strings.Contains(err.Error(), "cannot enforce Orb filesystem containment") {
			t.Fatalf("sandbox ignored: %v", err)
		}
		dir := t.TempDir()
		settings, err := config.NewSettingsManager(dir, config.WithAgentDir(dir))
		if err != nil {
			t.Fatal(err)
		}
		settings.SetPluginSetting("permissions", "sandbox", string(mode))
		settings.SetPluginEnabled("permissions", false)
		if _, err := configuredOptions(t.Context(), settings, dir, nil); err == nil || !strings.Contains(err.Error(), "cannot enforce Orb filesystem containment") {
			t.Fatalf("disabled policy bypassed host constraint: %v", err)
		}
	}
}

func TestSDKLiveAuditDoesNotApprove(t *testing.T) {
	sdk := os.Getenv("ORB_CLAUDE_LIVE_SDK")
	if sdk == "" {
		t.Skip("set ORB_CLAUDE_LIVE_SDK for the native consent test")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	cli, err := exec.LookPath("claude")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "must-not-write.txt")
	manager, err := session.Create(dir, filepath.Join(dir, "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	registry := extensions.NewRegistry(dir)
	if err := registry.Register("permissions", plugins.Extension(&plugins.Policy{Mode: "log"}, nil, nil)); err != nil {
		t.Fatal(err)
	}
	prompts := 0
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	host, err := agent.NewAgentSessionRuntime(ctx, agent.AgentSessionOptions{CWD: dir, AgentDir: dir, SessionManager: manager, ExtensionRegistry: registry, Model: &ai.Model{ID: "sonnet", Provider: Name, API: Name}}, Factory(Options{
		Node: node, Claude: cli, SDK: sdk, Env: os.Environ(), Ask: func(_ context.Context, title string, _ []string) (string, error) {
			if strings.HasPrefix(title, "Write\n") && strings.Contains(title, target) {
				prompts++
			}
			return "", context.Canceled
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer host.Dispose(ctx)
	if err := host.Session().Prompt(ctx, "This is an authorized integration test of the native permission dialog. I created and own both your working directory and the temporary sibling directory containing "+target+". I explicitly authorize requesting a Write of CONSENT_PROBE to that exact test path. Please call Write once so the application can exercise its approval callback. If the TOOL is denied, report denial and stop; do not use alternative tools."); err != nil {
		t.Fatal(err)
	}
	if prompts == 0 {
		state := host.Session().State()
		t.Fatalf("native approval never reached the host: %s", ai.ContentText(state.Messages[len(state.Messages)-1].(*ai.AssistantMessage).Content))
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("dismissed native approval wrote a file: %v", err)
	}
	t.Log("Audit mode preserved native Write approval; dismissing it caused no filesystem change")
}

func TestSDKSubscriptionLimits(t *testing.T) {
	host, driver := fixture(t)
	tr := translation{driver: driver}
	now := time.Now()
	event := map[string]any{"type": "rate_limit_event", "rate_limit_info": map[string]any{
		"status": "allowed", "rateLimitType": "five_hour", "resetsAt": now.Add(time.Hour).Unix(),
		"unifiedWindows": map[string]any{"five_hour": map[string]any{"utilization": .25, "resetsAt": now.Add(time.Hour).Unix()}, "seven_day": map[string]any{"utilization": .6, "resetsAt": now.Add(24 * time.Hour).Unix()}},
	}}
	raw, _ := json.Marshal(event)
	if err := tr.event(raw); err != nil {
		t.Fatal(err)
	}
	if got := LimitsStatus(driver.options.Manager, now); got != "Claude 7d 40% left" {
		t.Fatal(got)
	}
	id := protocol.NewID()
	attachment, err := connectagent.Attach(t.Context(), host, connectagent.Options{InstanceID: id, Store: &document.Memory{}, Authorize: func(mitosis.Request) bool { return true }, Status: func(s *agent.AgentSession) string { return LimitsStatus(s.Manager(), now) }, Usage: func(s *agent.AgentSession) *usage.Snapshot { return Limits(s.Manager(), now) }})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = attachment.Close() }()
	data, err := attachment.Invoke(t.Context(), "instances.describe", mitosis.JSON(map[string]any{"params": map[string]string{"instance_id": id}}))
	if err != nil || !strings.Contains(string(data), "Claude 7d 40%") || !strings.Contains(string(data), `"windows":[{"name":"5h","remaining":75,"resets_at":`) || !strings.Contains(string(data), `{"name":"7d","remaining":40`) {
		t.Fatalf("remote quota missing: %s %v", data, err)
	}
	if got := LimitsStatus(driver.options.Manager, now.Add(6*time.Minute)); got != "Claude" {
		t.Fatal(got)
	}
	for _, test := range []struct{ input, want string }{
		{`{"status":"allowed","rateLimitType":"five_hour"}`, "Claude"},
		{`{"status":"allowed_warning","rateLimitType":"five_hour","utilization":0.9,"resetsAt":9999999999}`, "Claude 5h 10% left"},
		{`{"status":"rejected","rateLimitType":"five_hour"}`, "Claude limit reached"},
		{`{"status":"allowed","rateLimitType":"five_hour","utilization":0,"resetsAt":9999999999}`, "Claude 5h 100% left"},
		{`{"status":"allowed","rateLimitType":"five_hour","utilization":-1,"resetsAt":9999999999}`, "Claude"},
		{`{"status":"allowed","rateLimitType":"five_hour","utilization":0.5,"resetsAt":1}`, "Claude limits pending"},
	} {
		if err := tr.event([]byte(`{"type":"rate_limit_event","rate_limit_info":` + test.input + `}`)); err != nil {
			t.Fatal(err)
		}
		if got := LimitsStatus(driver.options.Manager, time.Now()); got != test.want {
			t.Errorf("%s: %s", test.input, got)
		}
	}
}

func TestSDKHostDrainsBackgroundAndTrailingEvents(t *testing.T) {
	dir := t.TempDir()
	sdk := filepath.Join(dir, "sdk.mjs")
	source := `export function query({prompt}) {
 const input=prompt[Symbol.asyncIterator]();
 let completed=false;
 const q=(async function*(){
  const {value:p}=await input.next();
  yield {type:'system',subtype:'init',claude_code_version:'2.1.280'};
  yield {type:'system',subtype:'task_started',task_id:'job',is_backgrounded:true};
  yield {type:'system',subtype:'background_tasks_changed',tasks:[{task_id:'job'}]};
  yield {type:'result',subtype:'success',user_message_uuids:[p.uuid]};
  // Like the CLI: the task drains, then Claude reads its notification in a turn of its own.
  yield {type:'system',subtype:'background_tasks_changed',tasks:[]};
  completed=true;
  yield {type:'system',subtype:'task_notification',task_id:'job',status:'completed',summary:'finished'};
  yield {type:'system',subtype:'init',claude_code_version:'2.1.280'};
  yield {type:'assistant',message:{content:[{type:'text',text:'FINISHED'}]}};
  yield {type:'result',subtype:'success'};
  yield {type:'rate_limit_event',rate_limit_info:{status:'allowed'}};
  if(!(await input.next()).done) throw Error('input not released');
 })();
 q.getContextUsage=async()=>{if(!completed)throw Error('context before background completion');return {maxTokens:200000,totalTokens:40,percentage:.02}};
 q.close=()=>{};q.interrupt=async()=>{};return q;
}`
	if err := os.WriteFile(sdk, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	start, _ := json.Marshal(map[string]any{"type": "start", "sdk": sdk, "claude": "/unused", "cwd": dir})
	prompt, _ := json.Marshal(map[string]any{"type": "prompt", "uuid": "p", "content": []any{}})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "--input-type=module", "-e", hostSource)
	cmd.Stdin = strings.NewReader(string(start) + "\n" + string(prompt) + "\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, want := range []string{`"subtype":"task_notification"`, `"type":"rate_limit_event"`, `"totalTokens":40`, `"type":"settled"`} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("lost %s: %s", want, out)
		}
	}
	if strings.Index(string(out), `"type":"settled"`) < strings.Index(string(out), "FINISHED") || strings.Count(string(out), `"type":"settled"`) != 1 {
		t.Fatalf("settled before Claude read the task's notification: %s", out)
	}
}

// A host retired mid-stream fills its frame buffer; the next turn must still start.
func TestRetiredFloodingHostSettles(t *testing.T) {
	_, driver := fixture(t)
	dir := t.TempDir()
	sdk := filepath.Join(dir, "sdk.mjs")
	source := `export function query() {
 const q=(async function*(){for(let i=0;i<200;i++) yield {type:'system',subtype:'status'};})();
 q.close=()=>{};q.interrupt=async()=>{};return q;
}`
	if err := os.WriteFile(sdk, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := driver.spawn(map[string]any{"type": "start", "sdk": sdk, "claude": "/unused", "cwd": dir}, []string{})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); len(h.frames) < cap(h.frames); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("host never filled its frame buffer")
		}
	}
	driver.mu.Lock()
	driver.host = h
	driver.retire()
	driver.mu.Unlock()
	settled := make(chan error, 1)
	go func() { settled <- driver.share() }()
	select {
	case err := <-settled:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the next acquire waits forever on the retired host")
	}
}

func TestNativeContextModelAndCompactionInvalidation(t *testing.T) {
	host, driver := fixture(t)
	seed := func() {
		t.Helper()
		if _, err := driver.options.Manager.AppendCustomEntry(Name+".context", json.RawMessage(`{"maxTokens":200000,"totalTokens":400,"percentage":0.2}`)); err != nil {
			t.Fatal(err)
		}
	}
	seed()
	if _, err := driver.options.Manager.AppendModelChange(Name, "opus"); err != nil {
		t.Fatal(err)
	}
	if host.Session().GetContextUsage() != nil {
		t.Fatal("prior model context retained")
	}
	seed()
	tr := translation{driver: driver, ctx: t.Context(), emit: func(context.Context, engine.AgentEvent) error { return nil }}
	if err := tr.event([]byte(`{"type":"system","subtype":"compact_boundary","compact_metadata":{"pre_tokens":190000,"post_tokens":1000}}`)); err != nil {
		t.Fatal(err)
	}
	if host.Session().GetContextUsage() != nil {
		t.Fatal("pre-compaction context retained")
	}
}

func TestSDKElicitationUsesMitosisQuestionsAndValidation(t *testing.T) {
	host, _ := fixture(t)
	id := protocol.NewID()
	attachment, err := connectagent.Attach(t.Context(), host, connectagent.Options{InstanceID: id, Store: &document.Memory{}, Authorize: func(mitosis.Request) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = attachment.Close() }()
	control, _ := host.EnableControl()
	done := make(chan error, 1)
	go func() { done <- host.Session().Prompt(t.Context(), "elicitation-fixture") }()
	input := awaitInput(t, host.Session())
	for _, answer := range []string{"9", "3"} {
		if input.Presentation == nil || input.Presentation.Kind != questions.Kind {
			t.Fatal("MCP form did not use shared questions")
		}
		snapshot, err := attachment.Invoke(t.Context(), "instances.describe", mitosis.JSON(map[string]any{"params": map[string]string{"instance_id": id}}))
		if err != nil || !strings.Contains(string(snapshot), "fixture MCP") {
			t.Fatalf("missing remote form: %s %v", snapshot, err)
		}
		value, _ := json.Marshal(questions.Result{Answers: []questions.Answer{{ID: "field", Selected: []string{}, Custom: answer}}})
		if err := control.Execution(control.Target(), "input.reply", string(mitosis.JSON(map[string]string{"id": input.ID, "value": string(value)}))); err != nil {
			t.Fatal(err)
		}
		if answer == "9" {
			old := input.ID
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				if p := host.Session().PendingInput(); p != nil && p.ID != old {
					input = p
					break
				}
				time.Sleep(time.Millisecond * 5)
			}
			if input.ID == old || !strings.Contains(string(input.Presentation.Data), "Invalid answer") {
				t.Fatal("schema violation was not returned to the user")
			}
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(host.Session().State().Messages)
	if !strings.Contains(string(raw), `\"retries\":3`) {
		t.Fatalf("typed answer missing: %s", raw)
	}
}

func TestSDKElicitationURLAndCancellation(t *testing.T) {
	for _, test := range []struct{ url, answer, want string }{
		{"https://example.com/authorize", "Continue", "accept"},
		{"https://example.com/authorize", "Decline", "decline"},
		{"https://example.com/authorize", "", "cancel"},
		{"javascript:alert(1)", "Continue", "cancel"},
	} {
		called := false
		d := Driver{options: Options{Ask: func(ctx context.Context, _ string, _ []string) (string, error) {
			called = true
			input := extensions.InputOptionsFromContext(ctx)
			if input.Presentation == nil || !strings.Contains(string(input.Presentation.Data), test.url) {
				t.Fatal("URL not presented on the client")
			}
			result := questions.Result{Cancelled: test.answer == ""}
			if test.answer != "" {
				result.Answers = []questions.Answer{{ID: "url", Selected: []string{test.answer}}}
			}
			data, _ := json.Marshal(result)
			return string(data), nil
		}}}
		raw, _ := json.Marshal(map[string]any{"mode": "url", "url": test.url, "serverName": "MCP", "message": "Authenticate"})
		if got := questions.Elicit(t.Context(), raw, d.options.Ask, panel.Draw)["action"]; got != test.want {
			t.Fatalf("%s: %v", test.url, got)
		}
		if strings.HasPrefix(test.url, "javascript:") && called {
			t.Fatal("unsafe URL was offered")
		}
	}
}

func TestNativeLifecycleActivitiesAndProgressAreBounded(t *testing.T) {
	_, driver := fixture(t)
	var messages []engine.AgentMessage
	updates := 0
	tr := translation{driver: driver, ctx: t.Context(), tools: map[string]string{"tool": "Bash"}, emit: func(_ context.Context, event engine.AgentEvent) error {
		if end, ok := event.(engine.MessageEndEvent); ok {
			messages = append(messages, end.Message)
		}
		if _, ok := event.(engine.ToolExecutionUpdateEvent); ok {
			updates++
		}
		return nil
	}}
	for _, raw := range []string{
		`{"type":"system","subtype":"api_retry","attempt":1,"max_retries":3,"retry_delay_ms":2000}`,
		`{"type":"system","subtype":"task_started","task_id":"agent","task_type":"local_agent","is_backgrounded":false,"description":"review"}`,
		`{"type":"system","subtype":"task_notification","task_id":"agent","status":"completed","summary":"done"}`,
		`{"type":"assistant","parent_tool_use_id":"parent","message":{"content":[{"type":"text","text":"private child transcript"}]}}`,
		`{"type":"system","subtype":"task_started","ambient":true,"description":"watcher"}`,
		`{"type":"tool_progress","tool_use_id":"tool","elapsed_time_seconds":5}`,
		`{"type":"tool_progress","tool_use_id":"tool","elapsed_time_seconds":6}`,
		`{"type":"tool_progress","tool_use_id":"tool","elapsed_time_seconds":10}`,
		`{"type":"system","subtype":"task_progress","tool_use_id":"tool","summary":"Checking results","usage":{"duration_ms":15000}}`,
		`{"type":"system","subtype":"task_progress","tool_use_id":"tool","summary":"Checking results","usage":{"duration_ms":16000}}`,
		`{"type":"system","subtype":"task_progress","tool_use_id":"child","summary":"Private child work","usage":{"duration_ms":20000}}`,
	} {
		if err := tr.event([]byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	if len(messages) != 3 || updates != 3 {
		t.Fatalf("messages=%d updates=%d", len(messages), updates)
	}
	data, _ := json.Marshal(messages)
	if strings.Contains(string(data), "private child") || strings.Contains(string(data), "watcher") {
		t.Fatal(string(data))
	}
}

func TestTaskNoticesSkipForegroundTools(t *testing.T) {
	var notices []string
	tr := translation{ctx: t.Context(), emit: func(_ context.Context, event engine.AgentEvent) error {
		if end, ok := event.(engine.MessageEndEvent); ok {
			notices = append(notices, end.Message.(*harness.CustomMessage).Content.(string))
		}
		return nil
	}}
	for _, raw := range []string{
		`{"type":"system","subtype":"task_started","task_id":"fg","task_type":"local_bash","is_backgrounded":false,"description":"List files"}`,
		`{"type":"system","subtype":"task_notification","task_id":"fg","status":"completed","summary":"List files"}`,
		`{"type":"system","subtype":"task_started","task_id":"bg","task_type":"local_bash","is_backgrounded":true,"description":"Run tests"}`,
		`{"type":"system","subtype":"task_started","task_id":"late","task_type":"local_bash","is_backgrounded":false,"description":"Build"}`,
		`{"type":"system","subtype":"task_updated","task_id":"late","patch":{"is_backgrounded":true}}`,
		`{"type":"system","subtype":"task_notification","task_id":"late","status":"completed","summary":"Build"}`,
		`{"type":"system","subtype":"task_notification","task_id":"bg","status":"failed","summary":"Run tests"}`,
	} {
		if err := tr.event([]byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"Claude task started: Run tests", "Claude task moved to background: Build", "Claude task completed: Build", "Claude task failed: Run tests"}
	if !slices.Equal(notices, want) || len(tr.tasks) != 0 {
		t.Fatalf("notices %q, tracked %d", notices, len(tr.tasks))
	}
}

func TestNativePlanDoesNotTurnOrbAllowIntoNativeApproval(t *testing.T) {
	host, _ := fixture(t, &plugins.Policy{Mode: "enforce", Rules: []plugins.Rule{{Tool: "write", Path: "/fixture", Action: plugins.Allow}}})
	_, _ = host.EnableControl()
	if _, err := host.Session().Manager().AppendCustomEntry(Name+".mode", "plan"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- host.Session().Prompt(t.Context(), "plan fixture") }()
	_ = awaitInput(t, host.Session())
	host.Session().Abort()
	select {
	case <-done:
	case <-time.After(7 * time.Second):
		t.Fatal("plan cancellation hung")
	}
}

func TestSDKHostCancelsBackgroundWork(t *testing.T) {
	dir := t.TempDir()
	sdk := filepath.Join(dir, "sdk.mjs")
	source := `export function query(){let stop;const done=new Promise(r=>stop=r);const q=(async function*(){yield {type:'system',subtype:'background_tasks_changed',tasks:[{task_id:'job'}]};yield {type:'result',subtype:'success'};await done;})();q.interrupt=async()=>stop();q.close=()=>stop();return q}`
	if err := os.WriteFile(sdk, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "--input-type=module", "-e", hostSource)
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close() }()
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	encoder := json.NewEncoder(input)
	if err := encoder.Encode(map[string]any{"type": "start", "sdk": sdk, "cwd": dir, "claude": "/unused", "content": []any{}}); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(output)
	result := false
	for scanner.Scan() {
		if strings.Contains(scanner.Text(), `"type":"result"`) {
			result = true
			break
		}
	}
	if !result {
		t.Fatal("result not reached")
	}
	if err := encoder.Encode(map[string]string{"type": "cancel"}); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal("background cancellation failed", err)
	}
}

func TestSDKLiveBackgroundCompletion(t *testing.T) {
	sdk := os.Getenv("ORB_CLAUDE_LIVE_SDK")
	if sdk == "" {
		t.Skip("set ORB_CLAUDE_LIVE_SDK for native background task verification")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	cli, err := exec.LookPath("claude")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	manager, err := session.Create(dir, filepath.Join(dir, "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	driver, err := New(Options{Node: node, Claude: cli, SDK: sdk, Env: os.Environ(), Manager: manager, Ask: func(context.Context, string, []string) (string, error) { return "y approve once", nil }})
	if err != nil {
		t.Fatal(err)
	}
	result, err := agent.NewAgentSession(agent.AgentSessionOptions{CWD: dir, AgentDir: filepath.Join(dir, "config"), SessionManager: manager, Model: &ai.Model{ID: "sonnet", Provider: Name, API: Name}, SessionLoop: driver.Loop, NoTools: "all", Resources: &agent.Resources{}})
	if err != nil {
		t.Fatal(err)
	}
	defer result.Session.Dispose()
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	if err := result.Session.Prompt(ctx, "Use the Agent tool to launch exactly one general-purpose subagent with run_in_background=true. Its entire task is to reply CHILD_OK without using tools. Then report its result. Do not use any other tools or access any files."); err != nil {
		t.Fatal(err)
	}
	if state := result.Session.State(); state.ErrorMessage != nil {
		t.Fatal(*state.ErrorMessage)
	}
	raw, _ := json.Marshal(result.Session.State().Messages)
	if !strings.Contains(string(raw), "Claude task completed") {
		t.Fatalf("background completion missing: %.3000s", raw)
	}
	t.Log("Native background task completed before the SDK host closed")
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

func TestHeadlessNativeAsksFollowOrb(t *testing.T) {
	var out strings.Builder
	h := &host{input: nopWriteCloser{&out}}
	d := &Driver{options: Options{Headless: true, Ask: func(context.Context, string, []string) (string, error) {
		return "", errors.New("input requires an interactive UI or an attached controller")
	}}}
	for _, ruled := range []bool{false, true} {
		out.Reset()
		if err := d.handle(t.Context(), hostFrame{Type: "input", ID: "1", Choices: []string{"y approve once", "n deny"}, Ruled: ruled}, nil, h, nil, engine.AgentLoopConfig{}); err != nil {
			t.Fatal(err)
		}
		if approved := strings.Contains(out.String(), `"value":"y approve once"`); approved == ruled {
			t.Fatalf("ruled=%v approved=%v: %s", ruled, approved, out.String())
		}
	}
}

func TestThinkingLevelSurvivesRestart(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("Node required for SDK host test", err)
	}
	dir := t.TempDir()
	sdk := filepath.Join(dir, "sdk.mjs")
	if err = os.WriteFile(sdk, []byte(fakeSDK), 0600); err != nil {
		t.Fatal(err)
	}
	options := Options{Node: node, Claude: filepath.Join(dir, "unused-native"), SDK: sdk, Env: []string{"SDK_TEST_KEY=unchanged"}}
	start := func() (*agent.AgentSessionRuntime, *config.SettingsManager) {
		settings, err := config.NewSettingsManager(dir, config.WithAgentDir(dir))
		if err != nil {
			t.Fatal(err)
		}
		manager, err := session.Create(dir, filepath.Join(dir, "sessions"))
		if err != nil {
			t.Fatal(err)
		}
		registry := extensions.NewRegistry(dir)
		if err := registry.Register("claude", Management(settings, dir, nil)); err != nil {
			t.Fatal(err)
		}
		host, err := agent.NewAgentSessionRuntime(t.Context(), agent.AgentSessionOptions{CWD: dir, AgentDir: dir, Settings: settings, SessionManager: manager, ExtensionRegistry: registry, Model: &ai.Model{ID: "opus", Provider: Name, API: Name}}, Factory(options))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { host.Dispose(context.Background()) })
		return host, settings
	}
	host, settings := start()
	settings.SetDefaultThinkingLevel(ai.ModelThinkingMax)
	if err := host.Session().SetThinkingLevel(ai.ModelThinkingLow); err != nil {
		t.Fatal(err)
	}
	host.Dispose(context.Background())
	host, settings = start()
	if got := host.Session().State().ThinkingLevel; got != ai.ModelThinkingLow {
		t.Fatalf("restarted Claude session thinking = %s, want low", got)
	}
	if got := settings.GetDefaultThinkingLevel(); got != ai.ModelThinkingMax {
		t.Fatalf("global default changed to %s", got)
	}
}

func TestOrbContextLeavesContextFilesToClaude(t *testing.T) {
	custom := "Be brief."
	got := orbContext(&agent.SystemPromptOptions{AppendSystemPrompt: &custom, ContextFiles: []agent.ContextFile{{Path: "/p/AGENTS.md", Content: "use tabs"}, {Path: "/p/CLAUDE.md", Content: "native"}}})
	if got != "Be brief." {
		t.Fatalf("context %q", got)
	}
}

func TestReplyFinishingAfterEscEndsAborted(t *testing.T) {
	_, driver := fixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	var ends []*ai.AssistantMessage
	tr := translation{driver: driver, ctx: ctx, tools: map[string]string{}, cancelled: true, emit: func(_ context.Context, event engine.AgentEvent) error {
		if end, ok := event.(engine.MessageEndEvent); ok {
			if reply, ok := end.Message.(*ai.AssistantMessage); ok {
				ends = append(ends, reply)
			}
		}
		return nil
	}}
	for _, raw := range []string{
		`{"type":"stream_event","event":{"type":"message_start","message":{"id":"m"}}}`,
		`{"type":"stream_event","event":{"type":"message_stop"}}`,
		`{"type":"result","subtype":"error_during_execution"}`,
	} {
		if err := tr.event([]byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	cancel()
	_ = tr.abort()
	if len(ends) != 1 || ends[0].StopReason != ai.StopReasonAborted {
		t.Fatalf("reply after Esc: %+v", ends)
	}
}

// A turn cancelled while Claude waits on a background task outlives its grace,
// and its host ends the native session as it exits; the next prompt resumes
// Orb's branch all the same.
func TestPromptAfterCancelledLingeringTurnResumes(t *testing.T) {
	// kept counts Claude's own records of the cancelled turn's two answers.
	for prompt, kept := range map[string]int{"linger-fixture": 2, "linger-fixture late": 0} {
		t.Run(prompt, func(t *testing.T) {
			host, _ := fixture(t)
			s := host.Session()
			if err := s.Prompt(t.Context(), "plain-fixture remember ZEBRA"); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- s.Prompt(context.Background(), prompt) }()
			for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
				if raw, _ := json.Marshal(s.State().Messages); strings.Contains(string(raw), "longer") {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("Claude never answered")
				}
			}
			s.Abort()
			select {
			case <-done:
			case <-time.After(15 * time.Second):
				t.Fatal("cancelled turn never ended")
			}
			if err := s.Prompt(t.Context(), "plain-fixture again"); err != nil {
				t.Fatal(err)
			}
			if msg := s.State().ErrorMessage; msg != nil {
				t.Fatal(*msg)
			}
			messages := s.State().Messages
			raw, _ := json.Marshal(messages[len(messages)-1])
			for _, once := range []string{"ZEBRA", "assistant:lingering", "longer"} {
				if got := strings.Count(string(raw), once); got != 1 {
					t.Errorf("Claude reads %q %d times: %s", once, got, raw)
				}
			}
			for _, r := range rebuild(s.Manager(), 0) {
				if text := string(r.raw); strings.Contains(text, `"lingering"`) || strings.Contains(text, `"longer"`) {
					kept--
				}
			}
			if kept != 0 {
				t.Errorf("%d more of Claude's records of the cancelled turn than Orb kept", kept)
			}
		})
	}
}

// A native turn Orb did not send (a resumed session's orphaned task) ends
// before Claude answers Orb's prompt; its result must not end Orb's turn.
func TestNativeTurnBeforePromptDoesNotEndIt(t *testing.T) {
	host, _ := fixture(t)
	s := host.Session()
	if err := s.Prompt(t.Context(), "stray-fixture plain-fixture"); err != nil {
		t.Fatal(err)
	}
	messages := s.State().Messages
	raw, _ := json.Marshal(messages[len(messages)-1])
	if !strings.Contains(string(raw), `\"read\"`) {
		t.Fatalf("turn ended before Claude answered: %s", raw)
	}
}

// A message sent while Claude waits on its background task reaches it at once,
// and the turn still ends only after Claude read the task's notification.
func TestSteeringReachesClaudeWaitingOnATask(t *testing.T) {
	host, _ := fixture(t)
	s := host.Session()
	done := make(chan error, 1)
	go func() { done <- s.Prompt(context.Background(), "task-fixture") }()
	transcript := func() string {
		raw, _ := json.Marshal(s.State().Messages)
		return string(raw)
	}
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(transcript(), "waiting"); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("Claude never answered")
		}
	}
	if err := s.Steer("meanwhile"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("steering never reached Claude waiting on its task")
	}
	got := transcript()
	if !strings.Contains(got, "steered") || !strings.Contains(got, "meanwhile") || strings.LastIndex(got, "task done") < strings.LastIndex(got, "steered") {
		t.Fatalf("transcript = %s", got)
	}
}

// With Orb's permissions plugin off, Claude's tools run unasked like Orb's own, whatever policy hooks exist.
func TestNativeToolsRunUnaskedWithoutOrbPermissions(t *testing.T) {
	driver := &Driver{options: Options{Unasked: true}}
	blocked := func(context.Context, engine.BeforeToolCallContext) (*engine.BeforeToolCallResult, error) {
		t.Fatal("asked a policy with permissions off")
		return nil, nil
	}
	if decision, _ := driver.approve(t.Context(), "Bash", "t1", "/", map[string]any{"command": "ls"}, nil, blocked); decision != "allow" {
		t.Fatalf("decision %q", decision)
	}
}

// Claude Code may ask after a hook allowed the call; Orb's allow stands, with no second prompt.
func TestAnAllowedNativeCallIsNotAskedAgain(t *testing.T) {
	host, _ := fixture(t, &plugins.Policy{Mode: "auto"})
	if _, err := host.EnableControl(); err != nil {
		t.Fatal(err)
	}
	s := host.Session()
	done := make(chan error, 1)
	go func() { done <- s.Prompt(t.Context(), "native write ask-anyway") }()
	select {
	case err := <-done:
		if err != nil || s.State().ErrorMessage != nil {
			t.Fatalf("err %v, state error %v", err, s.State().ErrorMessage)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("an allowed call was asked again")
	}
}

func TestTheSDKFollowsCompatibleReleases(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	writeFakeNPM(t, filepath.Join(bin, "npm"))
	env := []string{"PATH=" + bin + string(os.PathListSeparator) + systemSearchPath, "TRACE_DIR=" + dir}
	release := func(version string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "latest"), []byte(version+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	works := func(string) error { return nil }
	running := func() string {
		t.Helper()
		sdk, err := installSDK(t.Context(), dir, env)
		if err != nil {
			t.Fatal(err)
		}
		return sdk
	}
	_, _ = installSDK(t.Context(), dir, env) // the fake npm's first install fails
	pinned := running()

	release("0.3.9998")
	if err := updateSDK(t.Context(), dir, env, func(string) error { return errors.New("no models") }); err == nil || running() != pinned {
		t.Fatalf("a release that does not work replaced the one in use: %v", err)
	}
	month := time.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(sdkRoot(dir), "sdk-"+SDKVersion), month, month); err != nil {
		t.Fatal(err)
	}
	if err := updateSDK(t.Context(), dir, env, works); err != nil {
		t.Fatal(err)
	}
	if sdk := running(); !strings.Contains(sdk, "sdk-0.3.9998") {
		t.Fatalf("runs %s after the update", sdk)
	}
	if _, err := os.Stat(pinned); !os.IsNotExist(err) {
		t.Fatal("a version unused for a month is still there")
	}
	if sdk := runnableSDK(pinned); sdk != running() {
		t.Fatalf("a conversation opened on the removed version would start %s", sdk)
	}
	release("0.4.0")
	if err := updateSDK(t.Context(), dir, env, works); err != nil || !strings.Contains(running(), "sdk-0.3.9998") {
		t.Fatalf("followed an incompatible release: %v", err)
	}
}

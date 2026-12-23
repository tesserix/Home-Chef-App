import {execFileSync} from "node:child_process";
import {resolve} from "node:path";
import {mkdirSync} from "node:fs";

// The version check is public and independent of RDS, session and messaging state.
export async function versionApi(hosts:string[], live:boolean) {
  const name="fe3dr-production-version";
  const out=resolve(".sst/version");
  mkdirSync(out,{recursive:true});
  execFileSync("go",["build","-trimpath","-tags","lambda.norpc","-ldflags=-s -w","-o",out+"/bootstrap","./cmd/version-lambda"],{
    cwd:"../../../apps/api",env:{...process.env,GOOS:"linux",GOARCH:"arm64",CGO_ENABLED:"0"}
  });
  const logs=new aws.cloudwatch.LogGroup("VersionLogs",{name:"/aws/lambda/"+name,retentionInDays:14});
  const role=new aws.iam.Role("VersionRuntime",{
    name,assumeRolePolicy:JSON.stringify({Version:"2012-10-17",Statement:[{
      Effect:"Allow",Action:"sts:AssumeRole",Principal:{Service:"lambda.amazonaws.com"}
    }]})
  });
  const policy=new aws.iam.RolePolicy("VersionLogsPolicy",{
    role:role.name,policy:$jsonStringify({Version:"2012-10-17",Statement:[{
      Effect:"Allow",Action:["logs:CreateLogStream","logs:PutLogEvents"],Resource:$interpolate`${logs.arn}:*`
    }]})
  });
  const fn=new aws.lambda.Function("VersionApi",{
    name,role:role.arn,runtime:"provided.al2023",architectures:["arm64"],handler:"bootstrap",
    memorySize:128,timeout:3,code:new $util.asset.FileArchive(out)
  },{dependsOn:[policy]});
  const tg=new aws.lb.TargetGroup("VersionTarget",{name,targetType:"lambda"});
  const permit=new aws.lambda.Permission("VersionAlbInvoke",{
    action:"lambda:InvokeFunction",function:fn.name,principal:"elasticloadbalancing.amazonaws.com",sourceArn:tg.arn
  });
  const attach=new aws.lb.TargetGroupAttachment("VersionBind",{targetGroupArn:tg.arn,targetId:fn.arn},{dependsOn:[permit]});
  if(live){
    const lb=await aws.lb.getLoadBalancer({name:"fe3dr-production"});
    const listener=await aws.lb.getListener({loadBalancerArn:lb.arn,port:443});
    new aws.lb.ListenerRule("VersionRoute",{
      listenerArn:listener.arn,priority:25,conditions:[
        {hostHeader:{values:[...hosts,"api.fe3dr.com"]}},
        {pathPattern:{values:["/api/v1/mobile/min-version"]}}
      ],actions:[{type:"forward",targetGroupArn:tg.arn}]
    },{dependsOn:[attach]});
  }
  return fn.name;
}

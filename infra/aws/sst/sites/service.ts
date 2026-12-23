// Terraform owns networking, Cognito, the API and the higher-priority API routes.
// SST owns the stateless web service and the GET/HEAD fallback on the same ALB.
export async function sites(account: string, digest: string, hosts: string[], standbyCount: number) {
  const name = "fe3dr-production";
  const vpcId = "vpc-025f1580efc00ec41";
  const [lb, sg, privateIds, repo, execution] = await Promise.all([
    aws.lb.getLoadBalancer({name}),
    aws.ec2.getSecurityGroup({ name: name + "-https", vpcId }),
    aws.ssm.getParameter({name:"/platform/network/clients/fe3dr/private-subnet-ids"}),
    aws.ecr.getRepository({name:name + "/web"}),
    aws.iam.getRole({name:name + "-execution"}),
  ]);
  if (lb.vpcId !== vpcId) throw new Error("Unexpected Fe3dr network");
  const listener = await aws.lb.getListener({loadBalancerArn:lb.arn, port:443});
  const tg = new aws.lb.TargetGroup("Portals", {
    name:name+"-web", vpcId, protocol:"HTTP", port:8080, targetType:"ip",
    healthCheck:{ path:"/_healthy", matcher:"200", healthyThreshold:2, interval:15 },
    deregistrationDelay:30,
  });
  const rule = new aws.lb.ListenerRule("WebRoutes", {
    listenerArn:listener.arn, priority:100,
    conditions:[{hostHeader:{values:hosts}},{httpRequestMethod:{values:["GET","HEAD"]}}],
    actions:[{type:"forward",targetGroupArn:tg.arn}],
  });
  const task = new aws.ecs.TaskDefinition("WebTask",{
    family:name+"-web", networkMode:"awsvpc", requiresCompatibilities:["FARGATE"],
    cpu:"256", memory:"512", executionRoleArn:execution.arn,
    runtimePlatform:{cpuArchitecture:"ARM64",operatingSystemFamily:"LINUX"},
    containerDefinitions: JSON.stringify([{
      name:"web",image:repo.repositoryUrl+"@"+digest,essential:true,
      portMappings:[{containerPort:8080}],
      logConfiguration:{logDriver:"awslogs",options:{"awslogs-group":"/ecs/"+name,"awslogs-region":"ap-south-1","awslogs-stream-prefix":"web"}},
    }]),
  });
  const service = new aws.ecs.Service("WebService",{
    name:name+"-web",cluster:"arn:aws:ecs:ap-south-1:"+account+":cluster/"+name,
    taskDefinition:task.arn,desiredCount:standbyCount,launchType:"FARGATE",
    networkConfiguration:{assignPublicIp:false,securityGroups:[sg.id],subnets:privateIds.value.split(",")},
    loadBalancers:[{containerName:"web",containerPort:8080,targetGroupArn:tg.arn}],
    waitForSteadyState:true,
    deploymentCircuitBreaker:{enable:true,rollback:true},
  },{dependsOn:[rule]});
  return service.name;
}

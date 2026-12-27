select(.family == "fe3dr-production" and .revision == $revision and
  .taskRoleArn == "arn:aws:iam::838547582458:role/fe3dr-production-runtime" and
  .executionRoleArn == "arn:aws:iam::838547582458:role/fe3dr-production-execution" and
  [.containerDefinitions[] | select(.name=="api").image] == [$previous] and
  [.containerDefinitions[] | select(.name=="chef-agent").image] == [$oldagent] and
  all(.containerDefinitions[] | select(.name=="api").environment[]; .name|startswith("DOCKET_")|not))
| del(.taskDefinitionArn,.revision,.status,.requiresAttributes,.compatibilities,.registeredAt,.registeredBy,.deregisteredAt)
| (.containerDefinitions[] | select(.name=="api")) |= (
    .image = $api
    | .environment += [{name:"DOCKET_SCHEMA_RELEASE",value:"20261227000001"},
        {name:"DOCKET_START_QUEUE",value:"https://sqs.ap-south-1.amazonaws.com/838547582458/fe3dr-production-docket-start"},
        {name:"DOCKET_WORK_QUEUE",value:"https://sqs.ap-south-1.amazonaws.com/838547582458/fe3dr-production-docket-work"}]
    | .dependsOn += [{containerName:"chef-agent",condition:"HEALTHY"}])
| (.containerDefinitions[] | select(.name=="chef-agent")) |= (
    .image = $agent
    | .healthCheck = {command:["CMD","/opt/adk-venv/bin/python","-c","import urllib.request; urllib.request.urlopen('http://127.0.0.1:8080/healthz',timeout=3).close()"],interval:10,timeout:5,retries:3,startPeriod:45})

import { readFileSync } from "node:fs";

export async function cdn(account: string, hosts: string[]) {
  const name = "fe3dr-production";
  const lb = await aws.lb.getLoadBalancer({name});
  if (account !== "838547582458" || lb.vpcId !== "vpc-025f1580efc00ec41") throw Error("Unexpected production network");
  // ACM reuses the existing validation CNAMEs across regions in this account.
  const cert = new aws.acm.Certificate("SitesCert", {
    region:"us-east-1", domainName:hosts[0], subjectAlternativeNames:hosts.slice(1), validationMethod:"DNS"
  });
  const validated = new aws.acm.CertificateValidation("SitesCertReady",{region:"us-east-1",certificateArn:cert.arn});
  const bucket = new aws.s3.BucketV2("SitesBucket",{bucket:name+"-portals-"+account});
  new aws.s3.BucketPublicAccessBlock("SitesPrivate",{
    bucket:bucket.id,blockPublicAcls:true,blockPublicPolicy:true,ignorePublicAcls:true,restrictPublicBuckets:true
  });
  new aws.s3.BucketVersioningV2("SitesVersions",{bucket:bucket.id,versioningConfiguration:{status:"Enabled"}});
  const control = new aws.cloudfront.OriginAccessControl("SitesControl",{
    name:name+"-sites",originAccessControlOriginType:"s3",signingBehavior:"always",signingProtocol:"sigv4"
  });
  const viewer = new aws.cloudfront.Function("SitesRouter",{
    name:name+"-sites",runtime:"cloudfront-js-2.0",publish:true,code:readFileSync("sites/viewer.js","utf8")
  });
  const assets = new aws.cloudfront.CachePolicy("SitesCache",{
    name:name+"-sites",minTtl:0,defaultTtl:0,maxTtl:31536000,
    parametersInCacheKeyAndForwardedToOrigin:{
      cookiesConfig:{cookieBehavior:"none"},headersConfig:{headerBehavior:"none"},
      queryStringsConfig:{queryStringBehavior:"none"},enableAcceptEncodingBrotli:true,enableAcceptEncodingGzip:true
    }
  });
  const cdn = new aws.cloudfront.Distribution("SitesCdn",{
    enabled:true,aliases:hosts,isIpv6Enabled:true,httpVersion:"http2and3",
    comment:"Fe3dr production portals",
    origins:[
      {originId:"static",domainName:bucket.bucketRegionalDomainName,originAccessControlId:control.id},
      {originId:"backend",domainName:lb.dnsName,customOriginConfig:{
        httpPort:80,httpsPort:443,originProtocolPolicy:"https-only",originSslProtocols:["TLSv1.2"]
      }}
    ],
    defaultCacheBehavior:{
      targetOriginId:"static",viewerProtocolPolicy:"redirect-to-https",compress:true,
      allowedMethods:["GET","HEAD"],cachedMethods:["GET","HEAD"],cachePolicyId:assets.id,
      responseHeadersPolicyId:"67f7725c-6f97-4210-82d7-5512b31e9d03",
      functionAssociations:[{eventType:"viewer-request",functionArn:viewer.arn}]
    },
    orderedCacheBehaviors:["/bff/*","/auth/*","/api/*","/health/*"].map(pathPattern=>({
      pathPattern,targetOriginId:"backend",viewerProtocolPolicy:"https-only",compress:true,
      allowedMethods:["GET","HEAD","OPTIONS","PUT","PATCH","POST","DELETE"],cachedMethods:["GET","HEAD"],
      cachePolicyId:"4135ea2d-6df8-44a3-9df3-4b5a84be39ad",
      originRequestPolicyId:"216adef6-5c7f-47e4-b989-5492eafa07d3"
    })),
    customErrorResponses:[403,404,500,502,503,504].map(errorCode=>({errorCode,errorCachingMinTtl:0})),
    restrictions:{geoRestriction:{restrictionType:"none"}},
    viewerCertificate:{acmCertificateArn:validated.certificateArn,sslSupportMethod:"sni-only",minimumProtocolVersion:"TLSv1.2_2021"}
  });
  new aws.s3.BucketPolicy("SitesRead",{
    bucket:bucket.id,policy:$jsonStringify({Version:"2012-10-17",Statement:[{
      Effect:"Allow",Principal:{Service:"cloudfront.amazonaws.com"},Action:"s3:GetObject",
      Resource:$interpolate`${bucket.arn}/*`,Condition:{StringEquals:{"AWS:SourceArn":cdn.arn}}
    }]})
  });
  return {domain:cdn.domainName,id:cdn.id,bucket:bucket.id};
}

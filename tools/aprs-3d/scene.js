import * as T from 'three';
import { RoundedBoxGeometry } from 'three/examples/jsm/geometries/RoundedBoxGeometry.js';
import { RoomEnvironment } from 'three/examples/jsm/environments/RoomEnvironment.js';
const S=384;
const r=new T.WebGLRenderer({antialias:true,alpha:true,preserveDrawingBuffer:true}); r.setSize(S,S); r.setPixelRatio(1);
r.toneMapping=T.ACESFilmicToneMapping; r.toneMappingExposure=.8; r.shadowMap.enabled=true; r.shadowMap.type=T.PCFSoftShadowMap; document.body.append(r.domElement);
const env=new T.PMREMGenerator(r).fromScene(new RoomEnvironment(),.04).texture;
const M=(c,ro=.42,me=0)=>new T.MeshPhysicalMaterial({color:c,roughness:ro,metalness:me,clearcoat:me?0:.5,clearcoatRoughness:.25});
const steel=M('#aeb8c2',.3,.55), dark=M('#20262c',.5), glass=M('#17242f',.08,.3), white=M('#f4f6f8',.4), red=M('#d63a2f'), tire=M('#15181b',.8), lamp=M('#ffe9a8',.2);
const add=(g,geo,m,x=0,y=0,z=0,rx=0,ry=0,rz=0)=>{const o=new T.Mesh(geo,m);o.position.set(x,y,z);o.rotation.set(rx,ry,rz);o.castShadow=o.receiveShadow=true;g.add(o);return o};
const box=(w,h,d,b=.06)=>new RoundedBoxGeometry(w,h,d,5,Math.min(b,w/2.01,h/2.01,d/2.01));
const cyl=(a,b,h,n=48)=>new T.CylinderGeometry(a,b,h,n); const sph=(a,n=48)=>new T.SphereGeometry(a,n,n);
const rod=(g,a,b,rad,m)=>{const A=new T.Vector3(...a),B=new T.Vector3(...b),d=B.clone().sub(A);const o=new T.Mesh(cyl(rad,rad,d.length(),12),m);o.position.copy(A).addScaledVector(d,.5);o.quaternion.setFromUnitVectors(new T.Vector3(0,1,0),d.normalize());o.castShadow=true;g.add(o)};
const extr=(pts,d,b=.03)=>{const s=new T.Shape();pts.forEach(([x,y],i)=>i?s.lineTo(x,y):s.moveTo(x,y));const e=new T.ExtrudeGeometry(s,{depth:d,bevelEnabled:true,bevelSize:b,bevelThickness:b,bevelSegments:4});e.translate(0,0,-d/2);return e};
const wheels=(g,xs,z,rad)=>xs.forEach(x=>[-z,z].forEach(q=>{add(g,cyl(rad,rad,.16),tire,x,rad,q,Math.PI/2);add(g,cyl(rad*.55,rad*.55,.18),steel,x,rad,q,Math.PI/2)}));
const tower=(g,h,top)=>{const n=4,b=.42;for(let i=0;i<n;i++){const a=i*Math.PI/2+Math.PI/4;const B=[Math.cos(a)*b,0,Math.sin(a)*b],t=[Math.cos(a)*top,h,Math.sin(a)*top];rod(g,B,t,.06,steel);
 for(let k=0;k<4;k++){const f=(q,w)=>{const A=w*Math.PI/2+Math.PI/4,R=b+(top-b)*q;return[Math.cos(A)*R,h*q,Math.sin(A)*R]};rod(g,f(k/4,i),f((k+1)/4,i+1),.034,steel);rod(g,f((k+1)/4,i),f((k+1)/4,i+1),.04,k%2?red:steel)}}};
const house=(g,wall,roof)=>{add(g,box(1.15,.72,.95,.03),M(wall),0,.36,0);add(g,extr([[-.78,0],[.78,0],[0,.62]],1.12),M(roof,.55),0,.72,0);add(g,box(.24,.44,.06,.02),M('#7a4a2b'),.1,.22,.48);add(g,box(.26,.24,.05,.02),glass,-.32,.4,.48);add(g,box(.05,.24,.3,.02),glass,.58,.4,0);add(g,box(.17,.4,.17,.02),M('#a65b45',.7),-.32,1.22,-.15)};
const O={
 home:g=>house(g,'#f3ead9','#c2452f'),
 me:g=>{house(g,'#ffffff','#1f9d57');rod(g,[.3,1.0,-.2],[.3,1.75,-.2],.03,steel);add(g,sph(.075),red,.3,1.78,-.2)},
 radio:g=>{tower(g,1.5,.1);rod(g,[0,1.5,0],[0,2.0,0],.03,white);add(g,sph(.08),red,0,2.0,0);[[.2,1.25,.1,.5],[-.2,1.0,.12,-.5]].forEach(([x,y,z,a])=>{add(g,new T.SphereGeometry(.26,40,20,0,6.3,0,.95),white,x,y,z,Math.PI/2.1,0,-a)});add(g,box(.36,.34,.3,.04),M('#e6eaee'),.62,.17,.35)},
 digi:g=>{tower(g,1.75,.09);[1.2,1.5,1.78].forEach((y,i)=>{rod(g,[-.42+i*.07,y,0],[.42-i*.07,y,0],.028,white)});add(g,sph(.08),red,0,1.86,0)},
 gate:g=>{const oc=M('#1d74c9',.18),la=M('#58b368',.5);add(g,sph(.74,64),oc,0,.95,0);
   const n=[[20,-60],[5,-52],[-12,-58],[-25,-65],[45,-100],[38,-85],[10,10],[-5,22],[28,20],[50,15],[52,40],[-20,25],[35,-110],[55,-75]];n.forEach(([la1,lo],i)=>{const a=la1*Math.PI/180,o=(lo+95)*Math.PI/180,R=.7;const b=add(g,sph(.2+.05*(i%3),24),la,Math.cos(a)*Math.sin(o)*R,.95+Math.sin(a)*R,Math.cos(a)*Math.cos(o)*R);b.lookAt(0,.95,0);b.scale.set(1,1,.4)});
   add(g,new T.TorusGeometry(.95,.035,16,90),M('#ffc53d',.25,.3),0,.95,0,Math.PI/2-.35,.25,0);add(g,sph(.1),M('#ffc53d',.25,.3),.8,1.05,.5)},
 weather:g=>{add(g,sph(.42),new T.MeshPhysicalMaterial({color:'#ffc21f',roughness:.35,emissive:'#ff9d00',emissiveIntensity:.35}),.36,1.3,-.25);[[-.45,.7,.1,.36],[0,.88,.12,.5],[.45,.72,.14,.38],[.05,.62,.3,.36],[-.2,.62,.2,.36]].forEach(([x,y,z,a])=>add(g,sph(a),M('#ffffff',.65),x,y,z))},
 car:g=>{const c=M('#d9372b',.22,.15);add(g,box(1.75,.4,.86,.14),c,0,.42,0);add(g,extr([[-.62,0],[.55,0],[.26,.42],[-.4,.42]],.66,.05),glass,-.05,.6,0);add(g,box(.62,.07,.68,.03),c,-.12,1.06,0);wheels(g,[-.52,.55],.4,.23);[-.28,.28].forEach(z=>add(g,sph(.085),lamp,.85,.46,z))},
 truck:g=>{add(g,box(1.2,.86,.86,.05),white,-.35,.82,0);add(g,box(.56,.72,.82,.1),M('#1f6fd1',.25,.1),.6,.68,0);add(g,box(.06,.28,.66,.02),glass,.87,.82,0);add(g,box(.3,.24,.84,.03),glass,.66,.82,0);add(g,box(1.8,.12,.7,.03),dark,0,.32,0);wheels(g,[-.65,-.25,.6],.4,.2)},
 bus:g=>{add(g,box(1.85,.92,.8,.12),M('#f2a516',.25,.05),0,.72,0);for(let i=0;i<4;i++)add(g,box(.34,.32,.83,.03),glass,-.63+i*.4,.88,0);add(g,box(.06,.42,.66,.02),glass,.91,.84,0);wheels(g,[-.55,.55],.36,.2)},
 bike:g=>{const c=M('#d9372b',.25,.2);[-.58,.58].forEach(x=>{add(g,new T.TorusGeometry(.38,.075,18,60),tire,x,.42,0);add(g,cyl(.08,.08,.14),steel,x,.42,0,Math.PI/2);for(let i=0;i<6;i++){const a=i*Math.PI/3;rod(g,[x,.42,0],[x+Math.cos(a)*.34,.42+Math.sin(a)*.34,0],.014,steel)}});[[[-.58,.42,0],[-.2,1.0,0]],[[-.2,1.0,0],[.42,1.05,0]],[[-.58,.42,0],[.02,.42,0]],[[.02,.42,0],[-.2,1.0,0]],[[.02,.42,0],[.42,1.05,0]],[[.58,.42,0],[.4,1.25,0]]].forEach(([a,b])=>rod(g,a,b,.05,c));add(g,box(.34,.09,.2,.04),dark,-.24,1.1,0);rod(g,[.4,1.25,-.28],[.4,1.25,.28],.04,dark)},
 walk:g=>{const p=M('#2563a8'),s=M('#e0a883',.6),j=M('#e0592a');const cap=(a,b,R,m)=>{rod(g,a,b,R,m);add(g,sph(R,24),m,...a);add(g,sph(R,24),m,...b)};cap([.02,.85,.1],[.28,.12,.1],.11,p);cap([.02,.85,-.1],[-.28,.12,-.1],.11,p);cap([.02,.95,0],[.05,1.38,0],.21,j);cap([.05,1.42,.24],[-.25,1.0,.3],.075,j);cap([.05,1.42,-.24],[.35,1.02,-.3],.075,j);add(g,sph(.19),s,.08,1.82,0)},
 boat:g=>{add(g,extr([[-.8,.42],[.92,.42],[.6,0],[-.62,0]],.5,.08),M('#f4f6f8',.3),0,.1,0);add(g,box(1.45,.07,.5,.03),M('#1f6fd1'),0,.36,.0);rod(g,[.05,.5,0],[.05,1.95,0],.035,steel);add(g,extr([[0,0],[.72,0],[0,1.25]],.02,.012),M('#f7f9fb',.6),.12,.62,0);add(g,extr([[0,0],[-.55,0],[0,1.1]],.02,.012),red,-.03,.62,0)},
 plane:g=>{const w=M('#f4f6f8',.25,.1),b=M('#1f6fd1',.25,.1);const k=new T.Group();add(k,new T.CapsuleGeometry(.17,1.4,12,32),w,0,0,0,0,0,Math.PI/2);add(k,extr([[.3,.12],[-.02,1.0],[-.24,1.0],[-.14,.12]],.05,.012),b,0,0,0,Math.PI/2);add(k,extr([[.3,-.12],[-.02,-1.0],[-.24,-1.0],[-.14,-.12]],.05,.012),b,0,0,0,Math.PI/2);add(k,extr([[-.6,.1],[-.82,.46],[-.95,.46],[-.86,.1]],.05,.012),b);add(k,extr([[-.62,-.38],[-.62,.38],[-.85,.38],[-.85,-.38]],.03,.01),b,0,0,0,Math.PI/2);add(k,sph(.13),glass,.66,.07,0);k.position.set(0,1.0,0);k.rotation.set(.12,.35,.2);g.add(k)},
 phone:g=>{const k=new T.Group();add(k,box(.86,1.65,.13,.08),dark);add(k,box(.76,1.45,.02,.02),new T.MeshPhysicalMaterial({color:'#2f9bff',emissive:'#1565d8',emissiveIntensity:.5,roughness:.1}),0,.02,.066);add(k,sph(.13),white,0,.15,.07).scale.z=.3;k.position.set(0,.88,0);k.rotation.set(-.12,.35,0);g.add(k)},
 camp:g=>{add(g,extr([[-.8,0],[.8,0],[0,1.15]],1.05,.03),M('#e8792b',.6),0,.02,0);add(g,extr([[-.3,0],[.3,0],[0,.85]],.02,.005),dark,0,.03,.57);rod(g,[0,1.1,-.6],[0,1.34,-.6],.03,steel)},
 other:g=>{rod(g,[0,0,0],[0,1.0,0],.05,steel);add(g,sph(.46),M('#d9372b',.15,.05),0,1.3,0)},
};
const C={home:'#8fa3b8',me:'#22b05f',radio:'#1b84a8',digi:'#5d6b7a',gate:'#6d56b0',weather:'#14958a',car:'#d97a1e',truck:'#d97a1e',bus:'#d97a1e',bike:'#d97a1e',walk:'#d97a1e',boat:'#2f62e0',plane:'#2f62e0',phone:'#5d6b7a',camp:'#8fa3b8',other:'#5d6b7a'};
window.kinds=Object.keys(O);
window.draw=k=>{const s=new T.Scene();s.environment=env;s.environmentIntensity=.6;
 const cam=new T.OrthographicCamera(-1.38,1.38,1.38,-1.38,.1,30);cam.position.set(2.6,3.1,5.2);cam.lookAt(0,.8,0);
 const l=new T.DirectionalLight('#fff',2.6);l.position.set(-3,6,4);l.castShadow=true;l.shadow.mapSize.set(2048,2048);Object.assign(l.shadow.camera,{left:-2,right:2,top:2.4,bottom:-2});l.shadow.radius=5;l.shadow.bias=-.0006;l.shadow.normalBias=.02;s.add(l);
 const g=new T.Group();add(g,cyl(1.2,1.2,.1,96),white,0,-.2,0);add(g,cyl(1.1,1.16,.14,96),M(C[k],.35),0,-.1,0);
 const o=new T.Group();O[k](o);o.position.y=-.03;const bb=new T.Box3().setFromObject(o),z=bb.getSize(new T.Vector3());const f=Math.min(2.0/Math.max(z.x,z.z,.1),2.05/z.y,1.35);o.scale.setScalar(f);o.rotation.y=['car','truck','bus','bike','boat','walk'].includes(k)?-.0:.0;g.add(o);s.add(g);r.render(s,cam);return r.domElement.toDataURL('image/png')};
window.ok=1;
